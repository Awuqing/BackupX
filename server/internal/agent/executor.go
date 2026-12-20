package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/storage"
	storageRclone "backupx/server/internal/storage/rclone"
	"backupx/server/pkg/compress"
	backupcrypto "backupx/server/pkg/crypto"
	"go.uber.org/zap"
)

// Executor 负责在 Agent 本地执行命令。
type Executor struct {
	client          *MasterClient
	tempDir         string
	backupRegistry  *backup.Registry
	storageRegistry *storage.Registry
	logger          *zap.Logger
}

// NewExecutor 构造执行器。预先初始化 backup runner 与 storage registry。
func NewExecutor(client *MasterClient, tempDir string) *Executor {
	backupRegistry := backup.NewDefaultRegistry()
	storageRegistry := storageRclone.NewDefaultRegistry()
	return &Executor{
		client:          client,
		tempDir:         tempDir,
		backupRegistry:  backupRegistry,
		storageRegistry: storageRegistry,
		logger:          zap.NewNop(),
	}
}

// SetLogger attaches the Agent process logger to execution and reporting paths.
func (e *Executor) SetLogger(logger *zap.Logger) {
	if logger != nil {
		e.logger = logger
	}
}

// ExecuteRunTask 处理 run_task 命令：拉规格 → 执行 runner → 压缩 → 上传 → 上报记录。
//
// 加密任务仅接收该备份记录的派生密钥，主密钥不离开 Master。
func (e *Executor) ExecuteRunTask(ctx context.Context, taskID, recordID uint) error {
	if err := e.ensureTempDir(); err != nil {
		e.reportRecordFailure(ctx, recordID, err.Error())
		return err
	}

	// 1) 拉取任务规格
	spec, err := e.client.GetTaskSpec(ctx, taskID, recordID)
	if err != nil {
		e.reportRecordFailure(ctx, recordID, fmt.Sprintf("拉取任务规格失败: %v", err))
		return err
	}
	e.appendLog(ctx, recordID, fmt.Sprintf("[agent] 开始执行任务 %s (type=%s)\n", spec.Name, spec.Type))

	// 2) 构造 backup.TaskSpec 并找对应 runner
	startedAt := time.Now().UTC()
	backupSpec := buildBackupTaskSpec(spec, startedAt, e.tempDir)
	runner, err := e.backupRegistry.Runner(backupSpec.Type)
	if err != nil {
		e.reportRecordFailure(ctx, recordID, fmt.Sprintf("不支持的备份类型: %v", err))
		return err
	}

	// 3) 运行 runner
	logger := newRecordLogger(ctx, e.client, e.logger, recordID)
	result, err := runner.Run(ctx, backupSpec, logger)
	if err != nil {
		e.reportRecordFailure(ctx, recordID, err.Error())
		return err
	}
	defer os.RemoveAll(result.TempDir)

	// 4) 可选 gzip 压缩
	finalPath := result.ArtifactPath
	if strings.EqualFold(spec.Compression, "gzip") && !strings.HasSuffix(strings.ToLower(finalPath), ".gz") {
		e.appendLog(ctx, recordID, "[agent] 开始压缩备份文件\n")
		compressedPath, compressErr := compress.GzipFile(finalPath)
		if compressErr != nil {
			e.reportRecordFailure(ctx, recordID, fmt.Sprintf("压缩失败: %v", compressErr))
			return compressErr
		}
		finalPath = compressedPath
	} else if strings.EqualFold(spec.Compression, "zstd") && !strings.HasSuffix(strings.ToLower(finalPath), ".zst") {
		e.appendLog(ctx, recordID, "[agent] 开始压缩备份文件（zstd）\n")
		compressedPath, compressErr := compress.ZstdFile(finalPath)
		if compressErr != nil {
			e.reportRecordFailure(ctx, recordID, fmt.Sprintf("压缩失败: %v", compressErr))
			return compressErr
		}
		finalPath = compressedPath
	}
	if spec.Encrypt {
		key, err := hex.DecodeString(spec.EncryptionKey)
		if err == nil {
			finalPath, err = backupcrypto.EncryptRecordFile(key, recordID, finalPath)
		}
		if err != nil {
			e.reportRecordFailure(ctx, recordID, fmt.Sprintf("加密失败: %v", err))
			return err
		}
	}
	info, err := os.Stat(finalPath)
	if err != nil {
		e.reportRecordFailure(ctx, recordID, fmt.Sprintf("获取文件信息失败: %v", err))
		return err
	}
	fileName := filepath.Base(finalPath)
	fileSize := info.Size()
	// 入队与实际开跑可能跨 UTC 零点。对象归属按 Master 的记录日期校验。
	recordTime := startedAt
	if spec.RecordStartedAt != nil && !spec.RecordStartedAt.IsZero() {
		recordTime = *spec.RecordStartedAt
	}
	storagePath := backup.BuildRecordStorageKey(spec.Type, recordTime, recordID, fileName)

	// 5) 计算 checksum（一次读一次）并上传到所有目标
	checksum, err := computeFileSHA256(finalPath)
	if err != nil {
		e.reportRecordFailure(ctx, recordID, fmt.Sprintf("计算 checksum 失败: %v", err))
		return err
	}
	if len(spec.StorageTargets) == 0 {
		e.reportRecordFailure(ctx, recordID, "没有关联的存储目标")
		return fmt.Errorf("no storage targets")
	}
	uploadResults := make([]StorageResultItem, 0, len(spec.StorageTargets))
	selectedStorageTargetID := uint(0)
	selectedStorageTransferMode := ""
	var uploadErrors []string
	for _, target := range spec.StorageTargets {
		if err := e.uploadToTarget(ctx, recordID, target, finalPath, storagePath, fileSize, checksum, spec.TaskID); err != nil {
			uploadResults = append(uploadResults, StorageResultItem{
				StorageTargetID:   target.ID,
				StorageTargetName: target.Name,
				Status:            "failed",
				TransferMode:      target.TransferMode,
				Error:             err.Error(),
			})
			uploadErrors = append(uploadErrors, fmt.Sprintf("%s: %v", target.Name, err))
			e.appendLog(ctx, recordID, fmt.Sprintf("[agent] 上传到存储目标 %s 失败: %v\n", target.Name, err))
			continue
		}
		if selectedStorageTargetID == 0 {
			selectedStorageTargetID = target.ID
			selectedStorageTransferMode = target.TransferMode
		}
		uploadResults = append(uploadResults, StorageResultItem{
			StorageTargetID:   target.ID,
			StorageTargetName: target.Name,
			Status:            "success",
			StoragePath:       storagePath,
			FileSize:          fileSize,
			TransferMode:      target.TransferMode,
		})
		e.appendLog(ctx, recordID, fmt.Sprintf("[agent] 已上传到存储目标 %s\n", target.Name))
	}
	if selectedStorageTargetID == 0 {
		msg := strings.Join(uploadErrors, "; ")
		if msg == "" {
			msg = "所有存储目标上传均失败"
		}
		e.reportRecordFailureWithUploadResults(ctx, recordID, msg, uploadResults)
		return fmt.Errorf("%s", msg)
	}

	// 6) 上报最终成功
	reportCtx, cancel := agentFinalizationContext(ctx)
	defer cancel()
	if err := e.client.UpdateRecord(reportCtx, recordID, RecordUpdate{
		Status:          "success",
		MySQLCheckpoint: result.MySQLCheckpoint, BaseRecordID: spec.BaseRecordID,
		FileName:             fileName,
		FileSize:             fileSize,
		Checksum:             checksum,
		StoragePath:          storagePath,
		StorageTargetID:      selectedStorageTargetID,
		StorageTransferMode:  selectedStorageTransferMode,
		StorageUploadResults: uploadResults,
		LogAppend:            fmt.Sprintf("[agent] 任务完成，总计 %d 字节\n", fileSize),
	}); err != nil {
		return fmt.Errorf("report backup success to master: %w", err)
	}
	return nil
}

// uploadToTarget 上传单个目标。为保持简化不做上传级重试（rclone 本身已有 low-level 重试）。
func (e *Executor) uploadToTarget(ctx context.Context, recordID uint, target StorageTargetConfig, filePath, objectKey string, fileSize int64, checksum string, taskID uint) error {
	if target.Disabled {
		return fmt.Errorf("存储目标 %d 已停用", target.ID)
	}
	if target.RemainingBytes != nil && fileSize > *target.RemainingBytes {
		return fmt.Errorf("超出存储目标配额（剩余 %d，新增 %d）", *target.RemainingBytes, fileSize)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open artifact: %w", err)
	}
	if target.TransferMode == storage.TransferModeMasterRelay {
		uploadErr := e.client.UploadArtifact(ctx, recordID, target.ID, objectKey, fileSize, checksum, f)
		return errors.Join(uploadErr, f.Close())
	}
	var rawConfig map[string]any
	if len(target.Config) > 0 {
		// DecodeRawConfig 通过 json 解析
		if err := jsonUnmarshalMap(target.Config, &rawConfig); err != nil {
			return errors.Join(fmt.Errorf("parse storage config: %w", err), f.Close())
		}
	}
	provider, err := e.storageRegistry.Create(ctx, target.Type, rawConfig)
	if err != nil {
		closeErr := f.Close()
		return errors.Join(fmt.Errorf("create provider: %w", err), closeErr)
	}
	defer e.closeStorage(ctx, provider)
	meta := map[string]string{
		"taskId":   fmt.Sprintf("%d", taskID),
		"recordId": fmt.Sprintf("%d", recordID),
	}
	uploadErr := provider.Upload(ctx, objectKey, f, fileSize, meta)
	return errors.Join(uploadErr, f.Close())
}

// appendLog 追加日志到 Master 记录（尽力而为，失败不中断主流程）
func (e *Executor) appendLog(ctx context.Context, recordID uint, line string) {
	if err := e.client.UpdateRecord(ctx, recordID, RecordUpdate{LogAppend: line}); err != nil {
		e.logger.Warn("append backup record log to master failed",
			zap.Uint("record_id", recordID),
			zap.Error(err))
	}
}

// reportRecordFailure 上报失败状态
func (e *Executor) reportRecordFailure(ctx context.Context, recordID uint, msg string) {
	e.reportRecordFailureWithUploadResults(ctx, recordID, msg, nil)
}

func (e *Executor) reportRecordFailureWithUploadResults(ctx context.Context, recordID uint, msg string, uploadResults []StorageResultItem) {
	reportCtx, cancel := agentFinalizationContext(ctx)
	defer cancel()
	if err := e.client.UpdateRecord(reportCtx, recordID, RecordUpdate{
		Status:               "failed",
		ErrorMessage:         msg,
		StorageUploadResults: uploadResults,
		LogAppend:            fmt.Sprintf("[agent] 错误: %s\n", msg),
	}); err != nil {
		e.logger.Error("report backup failure to master failed",
			zap.Uint("record_id", recordID),
			zap.Error(err))
	}
}

// agentFinalizationContext lets terminal state reach the Master even when the
// command context was canceled, while bounding shutdown/network delays.
func agentFinalizationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}

// buildBackupTaskSpec 把 AgentTaskSpec 转换为 backup.TaskSpec。
func buildBackupTaskSpec(spec *TaskSpec, startedAt time.Time, tempDir string) backup.TaskSpec {
	sourcePaths := parseStringListField(spec.SourcePaths)
	excludes := parseStringListField(spec.ExcludePatterns)
	return backup.TaskSpec{
		MySQLPITR: spec.MySQLPITR, MySQLBase: spec.MySQLBase,
		ID:              spec.TaskID,
		Name:            spec.Name,
		Type:            spec.Type,
		SourcePath:      spec.SourcePath,
		SourcePaths:     sourcePaths,
		ExcludePatterns: excludes,
		Database: backup.DatabaseSpec{
			Host:        spec.DBHost,
			Port:        spec.DBPort,
			User:        spec.DBUser,
			Password:    spec.DBPassword,
			Path:        spec.DBPath,
			Names:       []string{spec.DBName},
			ExtraConfig: spec.ExtraConfig,
		},
		Compression: spec.Compression,
		Encrypt:     spec.Encrypt,
		StartedAt:   startedAt,
		TempDir:     tempDir,
	}
}

func (e *Executor) ensureTempDir() error {
	if err := os.MkdirAll(e.tempDir, 0o755); err != nil {
		return fmt.Errorf("create agent temp dir: %w", err)
	}
	return nil
}

func parseStringListField(value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed == "[]" {
		return nil
	}
	var jsonItems []string
	if err := json.Unmarshal([]byte(trimmed), &jsonItems); err == nil {
		return compactStringList(jsonItems)
	}
	return compactStringList(strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == '\n' || r == '\r'
	}))
}

func compactStringList(items []string) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// recordLogger 把 runner 日志回传到 Master 记录。
// 实现 backup.LogWriter，每条日志追加到 record.log_content。
type recordLogger struct {
	ctx      context.Context
	client   *MasterClient
	logger   *zap.Logger
	recordID uint
}

func newRecordLogger(ctx context.Context, client *MasterClient, logger *zap.Logger, recordID uint) *recordLogger {
	return &recordLogger{ctx: ctx, client: client, logger: logger, recordID: recordID}
}

func (l *recordLogger) WriteLine(message string) {
	if err := l.client.UpdateRecord(l.ctx, l.recordID, RecordUpdate{LogAppend: message + "\n"}); err != nil {
		l.logger.Warn("append backup runner log to master failed",
			zap.Uint("record_id", l.recordID),
			zap.Error(err))
	}
}

// restoreLogger 把 runner 日志回传到 Master 恢复记录。
type restoreLogger struct {
	ctx       context.Context
	client    *MasterClient
	logger    *zap.Logger
	restoreID uint
}

func newRestoreLogger(ctx context.Context, client *MasterClient, logger *zap.Logger, restoreID uint) *restoreLogger {
	return &restoreLogger{ctx: ctx, client: client, logger: logger, restoreID: restoreID}
}

func (l *restoreLogger) WriteLine(message string) {
	if err := l.client.UpdateRestore(l.ctx, l.restoreID, RestoreUpdate{LogAppend: message + "\n"}); err != nil {
		l.logger.Warn("append restore runner log to master failed",
			zap.Uint("restore_record_id", l.restoreID),
			zap.Error(err))
	}
}

func (e *Executor) closeStorage(ctx context.Context, provider storage.StorageProvider) {
	if err := storage.CloseProvider(ctx, provider); err != nil {
		e.logger.Warn("close agent storage provider failed", zap.String("provider", provider.Type()), zap.Error(err))
	}
}

// DeleteStorageObject 在 Agent 本机上删除指定存储对象（供跨节点清理调用）。
func (e *Executor) DeleteStorageObject(ctx context.Context, targetType string, targetConfig map[string]any, storagePath string) error {
	provider, err := e.storageRegistry.Create(ctx, targetType, targetConfig)
	if err != nil {
		return fmt.Errorf("create provider: %w", err)
	}
	defer e.closeStorage(ctx, provider)
	return provider.Delete(ctx, storagePath)
}

// ExecuteRestore 处理 restore_record 命令：拉规格 → 下载 → 解压 → 执行 runner.Restore → 上报结果。
//
// 与 ExecuteRunTask 对称，但方向相反：
//   - 下载：直连共享存储，或通过 Master 中转其本地磁盘对象
//   - 解密：使用 Master 为该记录下发的派生密钥
//   - 执行：backup.Registry.Runner(spec.Type).Restore
//   - 上报：通过 UpdateRestore（status/logAppend）
func (e *Executor) ExecuteRestore(ctx context.Context, restoreRecordID uint) error {
	if err := e.ensureTempDir(); err != nil {
		e.reportRestoreFailure(ctx, restoreRecordID, err.Error())
		return err
	}

	spec, err := e.client.GetRestoreSpec(ctx, restoreRecordID)
	if err != nil {
		e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("拉取恢复规格失败: %v", err))
		return err
	}
	e.appendRestoreLog(ctx, restoreRecordID, fmt.Sprintf("[agent] 开始恢复 %s (type=%s)\n", spec.TaskName, spec.Type))

	tmpDir, err := os.MkdirTemp(e.tempDir, "restore-*")
	if err != nil {
		e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("创建恢复临时目录失败: %v", err))
		return err
	}
	defer os.RemoveAll(tmpDir)

	artifacts := spec.Artifacts
	if len(artifacts) == 0 {
		artifacts = []RestoreArtifact{{BackupRecordID: spec.BackupRecordID, FileName: spec.FileName, StoragePath: spec.StoragePath, Checksum: spec.Checksum, EncryptionKey: spec.EncryptionKey, Storage: spec.Storage}}
	}
	paths := make([]string, 0, len(artifacts))
	for _, artifact := range artifacts {
		item := *spec
		item.BackupRecordID, item.FileName, item.StoragePath, item.Checksum, item.EncryptionKey, item.Storage = artifact.BackupRecordID, artifact.FileName, artifact.StoragePath, artifact.Checksum, artifact.EncryptionKey, artifact.Storage
		dir, err := os.MkdirTemp(tmpDir, "artifact-*")
		if err != nil {
			e.reportRestoreFailure(ctx, restoreRecordID, err.Error())
			return err
		}
		prepared, err := e.prepareRestoreArtifact(ctx, restoreRecordID, &item, dir)
		if err != nil {
			return err
		}
		paths = append(paths, prepared)
	}

	// 4) 运行 runner.Restore
	taskSpec := buildRestoreBackupTaskSpec(spec, time.Now().UTC(), tmpDir)
	runner, err := e.backupRegistry.Runner(taskSpec.Type)
	if err != nil {
		e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("不支持的备份类型: %v", err))
		return err
	}
	logger := newRestoreLogger(ctx, e.client, e.logger, restoreRecordID)
	if spec.RestoreTime != nil {
		taskSpec.RestoreTime = *spec.RestoreTime
	}
	if mysqlRunner, ok := runner.(*backup.MySQLRunner); ok {
		for i, artifact := range paths {
			prepared, err := mysqlRunner.PrepareRestore(ctx, taskSpec, artifact, logger)
			if err != nil {
				e.reportRestoreFailure(ctx, restoreRecordID, err.Error())
				return err
			}
			paths[i] = prepared
		}
	}
	for _, preparedPath := range paths {
		if err := runner.Restore(ctx, taskSpec, preparedPath, logger); err != nil {
			e.reportRestoreFailure(ctx, restoreRecordID, err.Error())
			return err
		}
	}

	// 5) 上报成功
	reportCtx, cancel := agentFinalizationContext(ctx)
	defer cancel()
	if err := e.client.UpdateRestore(reportCtx, restoreRecordID, RestoreUpdate{
		Status:    "success",
		LogAppend: "[agent] 恢复执行完成\n",
	}); err != nil {
		return fmt.Errorf("report restore success to master: %w", err)
	}
	return nil
}

func (e *Executor) appendRestoreLog(ctx context.Context, restoreID uint, line string) {
	if err := e.client.UpdateRestore(ctx, restoreID, RestoreUpdate{LogAppend: line}); err != nil {
		e.logger.Warn("append restore log to master failed",
			zap.Uint("restore_record_id", restoreID),
			zap.Error(err))
	}
}

func (e *Executor) reportRestoreFailure(ctx context.Context, restoreID uint, msg string) {
	reportCtx, cancel := agentFinalizationContext(ctx)
	defer cancel()
	if err := e.client.UpdateRestore(reportCtx, restoreID, RestoreUpdate{
		Status:       "failed",
		ErrorMessage: msg,
		LogAppend:    fmt.Sprintf("[agent] 错误: %s\n", msg),
	}); err != nil {
		e.logger.Error("report restore failure to master failed",
			zap.Uint("restore_record_id", restoreID),
			zap.Error(err))
	}
}

// buildRestoreBackupTaskSpec 把 RestoreSpec 转成 backup.TaskSpec。
func buildRestoreBackupTaskSpec(spec *RestoreSpec, startedAt time.Time, tempDir string) backup.TaskSpec {
	return backup.TaskSpec{
		ID:              spec.TaskID,
		Name:            spec.TaskName,
		Type:            spec.Type,
		SourcePath:      spec.SourcePath,
		SourcePaths:     spec.SourcePaths,
		ExcludePatterns: nil,
		Database: backup.DatabaseSpec{
			Host:        spec.DBHost,
			Port:        spec.DBPort,
			User:        spec.DBUser,
			Password:    spec.DBPassword,
			Path:        spec.DBPath,
			Names:       []string{spec.DBName},
			ExtraConfig: spec.ExtraConfig,
		},
		Compression: spec.Compression,
		Encrypt:     spec.Encrypt,
		StartedAt:   startedAt,
		TempDir:     tempDir,
	}
}

// writeReaderToLocal 把 reader 写到本地文件（Agent 侧工具函数）。
func writeReaderToLocal(targetPath string, reader io.ReadCloser) (err error) {
	defer func() {
		err = errors.Join(err, reader.Close())
	}()
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	file, err := os.Create(targetPath)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, reader)
	return errors.Join(copyErr, file.Close())
}

// 辅助函数

func computeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (e *Executor) prepareRestoreArtifact(ctx context.Context, restoreRecordID uint, spec *RestoreSpec, tmpDir string) (string, error) {
	// 1) 下载
	fileName := spec.FileName
	if strings.TrimSpace(fileName) == "" {
		fileName = filepath.Base(spec.StoragePath)
	}
	artifactPath := filepath.Join(tmpDir, filepath.Base(fileName))
	e.appendRestoreLog(ctx, restoreRecordID, fmt.Sprintf("[agent] 下载备份文件 %s\n", spec.StoragePath))
	var reader io.ReadCloser
	var err error
	if spec.Storage.TransferMode == storage.TransferModeMasterRelay {
		reader, err = e.client.DownloadRestoreArtifact(ctx, restoreRecordID, spec.BackupRecordID)
	} else {
		var rawConfig map[string]any
		if len(spec.Storage.Config) > 0 {
			if err := jsonUnmarshalMap(spec.Storage.Config, &rawConfig); err != nil {
				e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("解析存储配置失败: %v", err))
				return "", err
			}
		}
		provider, providerErr := e.storageRegistry.Create(ctx, spec.Storage.Type, rawConfig)
		if providerErr != nil {
			e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("创建存储客户端失败: %v", providerErr))
			return "", providerErr
		}
		reader, err = storage.OpenDownload(ctx, provider, spec.StoragePath)
	}
	if err != nil {
		e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("下载备份失败: %v", err))
		return "", err
	}
	if err := writeReaderToLocal(artifactPath, reader); err != nil {
		e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("写入备份文件失败: %v", err))
		return "", err
	}

	// 2.5) 完整性校验：还原前比对下载对象的 SHA-256（与 Master 本地恢复路径一致）。
	// 拒绝还原损坏或被篡改的备份；早期无 checksum 的备份跳过（向后兼容）。
	if strings.TrimSpace(spec.Checksum) != "" {
		e.appendRestoreLog(ctx, restoreRecordID, "[agent] 校验备份完整性（SHA-256）\n")
		actual, sumErr := computeFileSHA256(artifactPath)
		if sumErr != nil {
			msg := fmt.Sprintf("计算校验和失败: %v", sumErr)
			e.reportRestoreFailure(ctx, restoreRecordID, msg)
			return "", fmt.Errorf("%s", msg)
		}
		if !strings.EqualFold(actual, spec.Checksum) {
			msg := "备份文件完整性校验失败：SHA-256 不匹配，文件可能已损坏或被篡改"
			e.reportRestoreFailure(ctx, restoreRecordID, msg)
			return "", fmt.Errorf("%s（期望 %s，实际 %s）", msg, spec.Checksum, actual)
		}
		e.appendRestoreLog(ctx, restoreRecordID, "[agent] 完整性校验通过\n")
	}

	// 3) 校验后解密，再解压
	preparedPath := artifactPath
	if strings.HasSuffix(strings.ToLower(preparedPath), ".enc") {
		key, err := hex.DecodeString(spec.EncryptionKey)
		if err == nil {
			preparedPath, err = backupcrypto.DecryptRecordFile(key, spec.BackupRecordID, preparedPath)
		}
		if err != nil {
			e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("解密失败: %v", err))
			return "", err
		}
	}
	if strings.HasSuffix(strings.ToLower(preparedPath), ".gz") {
		e.appendRestoreLog(ctx, restoreRecordID, "[agent] 解压 gzip 压缩\n")
		decompressed, err := compress.GunzipFile(preparedPath)
		if err != nil {
			e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("解压失败: %v", err))
			return "", err
		}
		preparedPath = decompressed
	}
	if strings.HasSuffix(strings.ToLower(preparedPath), ".zst") {
		e.appendRestoreLog(ctx, restoreRecordID, "[agent] 解压 zstd 压缩\n")
		decompressed, err := compress.UnzstdFile(preparedPath)
		if err != nil {
			e.reportRestoreFailure(ctx, restoreRecordID, fmt.Sprintf("解压失败: %v", err))
			return "", err
		}
		preparedPath = decompressed
	}

	return preparedPath, nil
}
