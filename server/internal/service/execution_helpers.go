package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	"backupx/server/pkg/compress"
	backupcrypto "backupx/server/pkg/crypto"
)

// 本文件集中放置「备份执行 / 恢复 / 验证 / 复制」四个执行服务共享的执行期辅助逻辑。
//
// 历史上这些函数（解密存储配置创建 provider、按后缀解密解压归档、判定远程节点、
// 跨节点 local_disk 保护、构建任务执行规格）在四个服务里各复制了一份，差异仅在
// 字段名与少量错误码/日志文案。重复实现既增加维护成本，也容易出现"改了一处忘了
// 另一处"的不一致缺陷。这里抽取为单一实现，各服务通过薄封装方法委托调用，调用方
// 无需改动。

// fileSHA256 计算文件内容的 SHA-256（小写 hex），与备份上传时记录到
// BackupRecord.Checksum 的格式一致，用于恢复/复制前的完整性校验。
func fileSHA256(path string) (string, error) {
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

// verifyArtifactChecksum 校验下载到本地的备份对象与记录的 SHA-256 是否一致。
// expected 为空时跳过（兼容早期未记录 checksum 的备份）；不一致返回结构化错误，
// 调用方应据此中止恢复，避免还原已损坏或被篡改的数据。
func verifyArtifactChecksum(path, expected string) error {
	expected = strings.TrimSpace(expected)
	if expected == "" {
		return nil
	}
	actual, err := fileSHA256(path)
	if err != nil {
		return apperror.Internal("BACKUP_CHECKSUM_READ_FAILED", "无法读取备份文件计算校验和", err)
	}
	if !strings.EqualFold(actual, expected) {
		// 包装错误同样使用中文并附上期望/实际哈希：apperror.Error() 会优先返回包装错误，
		// 而恢复记录的 ErrorMessage 取自 err.Error()，需保证对用户可读。
		return apperror.BadRequest("BACKUP_CHECKSUM_MISMATCH",
			"备份文件完整性校验失败：SHA-256 不匹配，文件可能已损坏或被篡改",
			fmt.Errorf("备份文件完整性校验失败：SHA-256 不匹配（期望 %s，实际 %s），文件可能已损坏或被篡改", expected, actual))
	}
	return nil
}

// resolveStorageProvider 查询存储目标、解密其配置并创建 provider。
func resolveStorageProvider(ctx context.Context, targets repository.StorageTargetRepository, registry *storage.Registry, cipher *codec.ConfigCipher, targetID uint) (storage.StorageProvider, error) {
	target, err := loadStorageTarget(ctx, targets, targetID)
	if err != nil {
		return nil, err
	}
	return storageProviderFromTarget(ctx, registry, cipher, target)
}

func loadStorageTarget(ctx context.Context, targets repository.StorageTargetRepository, targetID uint) (*model.StorageTarget, error) {
	target, err := targets.FindByID(ctx, targetID)
	if err != nil {
		return nil, apperror.Internal("BACKUP_STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if target == nil {
		return nil, apperror.BadRequest("BACKUP_STORAGE_TARGET_INVALID", "关联的存储目标不存在", nil)
	}
	return target, nil
}

// 停用目标禁止接收新备份，历史归档仍可按原路径读取和恢复。
func checkWriteTarget(target *model.StorageTarget) error {
	if target == nil {
		return apperror.BadRequest("BACKUP_STORAGE_TARGET_INVALID", "关联的存储目标不存在", nil)
	}
	if !target.Enabled {
		return apperror.BadRequest("BACKUP_STORAGE_TARGET_DISABLED", fmt.Sprintf("存储目标 %d 已停用", target.ID), nil)
	}
	return nil
}

// 入队或退避后重新检查，防止配置改变时将同一份归档送往另一位置。
func recheckWriteTarget(ctx context.Context, targets repository.StorageTargetRepository, expected *model.StorageTarget) error {
	current, err := loadStorageTarget(ctx, targets, expected.ID)
	if err != nil {
		return err
	}
	if err := checkWriteTarget(current); err != nil {
		return err
	}
	if current.Type != expected.Type || current.ConfigCiphertext != expected.ConfigCiphertext || current.QuotaBytes != expected.QuotaBytes {
		return apperror.Conflict("BACKUP_STORAGE_TARGET_CHANGED", "存储配置已变更，请核对目标后重新执行", nil)
	}
	return nil
}

func storageProviderFromTarget(ctx context.Context, registry *storage.Registry, cipher *codec.ConfigCipher, target *model.StorageTarget) (storage.StorageProvider, error) {
	configMap := map[string]any{}
	if err := cipher.DecryptJSON(target.ConfigCiphertext, &configMap); err != nil {
		return nil, apperror.Internal("BACKUP_STORAGE_TARGET_DECRYPT_FAILED", "无法解密存储目标配置", err)
	}
	return registry.Create(ctx, target.Type, configMap)
}

// prepareBackupArtifact 按文件后缀依次解密(.enc)与解压(.gz)，返回最终可读路径。
// logger 可为 nil（此时静默执行）。
func prepareBackupArtifact(cipher *codec.ConfigCipher, artifactPath string, logger *backup.ExecutionLogger) (string, error) {
	current := artifactPath
	if strings.HasSuffix(strings.ToLower(current), ".enc") {
		if logger != nil {
			logger.Infof("检测到加密后缀，开始解密")
		}
		decrypted, err := backupcrypto.DecryptFile(cipher.Key(), current)
		if err != nil {
			return "", err
		}
		current = decrypted
	}
	if strings.HasSuffix(strings.ToLower(current), ".gz") {
		if logger != nil {
			logger.Infof("检测到 gzip 压缩，开始解压")
		}
		decompressed, err := compress.GunzipFile(current)
		if err != nil {
			return "", err
		}
		current = decompressed
	}
	if strings.HasSuffix(strings.ToLower(current), ".zst") {
		if logger != nil {
			logger.Infof("检测到 zstd 压缩，开始解压")
		}
		decompressed, err := compress.UnzstdFile(current)
		if err != nil {
			return "", err
		}
		current = decompressed
	}
	return current, nil
}

// 单机模式未接入节点仓储。集群模式中，已指定的执行节点必须能被确认，
// 不能因为节点被移除或查询失败而改在 Master 执行。
func resolveRemoteExecutionNode(ctx context.Context, nodeRepo repository.NodeRepository, nodeID uint) (*model.Node, error) {
	if nodeRepo == nil || nodeID == 0 {
		return nil, nil
	}
	node, err := nodeRepo.FindByID(ctx, nodeID)
	if err != nil {
		return nil, apperror.Internal("EXECUTION_NODE_LOOKUP_FAILED", "无法检查执行节点", err)
	}
	if node == nil {
		return nil, apperror.Conflict("EXECUTION_NODE_NOT_FOUND", fmt.Sprintf("执行节点 #%d 不存在，已停止调度", nodeID), nil)
	}
	if node.IsLocal {
		return nil, nil
	}
	return node, nil
}

// remoteDiskOwner 仅对 Agent 直写的本地磁盘返回远端节点。归属不明时，
// 禁止把远端路径当成 Master 本地同名文件继续读写。
func remoteDiskOwner(ctx context.Context, nodes repository.NodeRepository, targets repository.StorageTargetRepository, record *model.BackupRecord) (*model.Node, *model.StorageTarget, error) {
	if record == nil || record.NodeID == 0 || record.StorageTransferMode == storage.TransferModeMasterRelay {
		return nil, nil, nil
	}
	target, err := targets.FindByID(ctx, record.StorageTargetID)
	if err != nil {
		return nil, nil, apperror.Internal("BACKUP_STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if target == nil {
		return nil, nil, apperror.BadRequest("BACKUP_STORAGE_TARGET_INVALID", "备份存储目标不存在", nil)
	}
	if !strings.EqualFold(target.Type, storage.TypeLocalDisk) {
		return nil, target, nil
	}
	if nodes != nil {
		node, err := nodes.FindByID(ctx, record.NodeID)
		if err != nil {
			return nil, nil, apperror.Internal("BACKUP_RECORD_NODE_GET_FAILED", "无法确认本地磁盘所属节点", err)
		}
		if node != nil {
			if node.IsLocal {
				return nil, target, nil
			}
			return node, target, nil
		}
	}
	return nil, nil, apperror.Conflict("BACKUP_RECORD_NODE_UNKNOWN", fmt.Sprintf("无法确认本地磁盘所属节点 #%d，已停止访问", record.NodeID), nil)
}

func validateCrossNodeLocalDisk(ctx context.Context, nodeRepo repository.NodeRepository, targets repository.StorageTargetRepository, record *model.BackupRecord, errCode, opName string) error {
	node, _, err := remoteDiskOwner(ctx, nodeRepo, targets, record)
	if err != nil || node == nil {
		return err
	}
	return apperror.BadRequest(errCode,
		fmt.Sprintf("备份位于节点 %s 的本地磁盘（local_disk），Master 无法跨节点%s。", node.Name, opName),
		nil)
}

// buildBackupTaskSpec 由备份任务构建执行规格：解析排除规则/源路径、解密 DB 密码、
// 保留 ExtraConfig 给相应执行器解析。被备份执行与恢复服务共享。
func buildBackupTaskSpec(cipher *codec.ConfigCipher, task *model.BackupTask, startedAt time.Time, tempDir string) (backup.TaskSpec, error) {
	excludePatterns := []string{}
	if strings.TrimSpace(task.ExcludePatterns) != "" {
		if err := json.Unmarshal([]byte(task.ExcludePatterns), &excludePatterns); err != nil {
			return backup.TaskSpec{}, apperror.Internal("BACKUP_TASK_DECODE_FAILED", "无法解析排除规则", err)
		}
	}
	password := ""
	if strings.TrimSpace(task.DBPasswordCiphertext) != "" {
		plain, err := cipher.Decrypt(task.DBPasswordCiphertext)
		if err != nil {
			return backup.TaskSpec{}, apperror.Internal("BACKUP_TASK_DECRYPT_FAILED", "无法解密数据库密码", err)
		}
		password = string(plain)
	}
	sourcePaths := []string{}
	if strings.TrimSpace(task.SourcePaths) != "" {
		if err := json.Unmarshal([]byte(task.SourcePaths), &sourcePaths); err != nil {
			return backup.TaskSpec{}, apperror.Internal("BACKUP_TASK_DECODE_FAILED", "无法解析源路径配置", err)
		}
	}
	dbSpec := backup.DatabaseSpec{
		Host:        task.DBHost,
		Port:        task.DBPort,
		User:        task.DBUser,
		Password:    password,
		Names:       []string{task.DBName},
		Path:        task.DBPath,
		ExtraConfig: task.ExtraConfig,
	}
	if raw := strings.TrimSpace(task.ExtraConfig); raw != "" && !json.Valid([]byte(raw)) {
		return backup.TaskSpec{}, apperror.Internal("BACKUP_TASK_DECODE_FAILED", "无法解析扩展配置", nil)
	}
	return backup.TaskSpec{
		ID:              task.ID,
		Name:            task.Name,
		Type:            task.Type,
		SourcePath:      task.SourcePath,
		SourcePaths:     sourcePaths,
		ExcludePatterns: excludePatterns,
		StorageTargetID: task.StorageTargetID,
		Compression:     task.Compression,
		Encrypt:         task.Encrypt,
		RetentionDays:   task.RetentionDays,
		MaxBackups:      task.MaxBackups,
		StartedAt:       startedAt,
		TempDir:         tempDir,
		Database:        dbSpec,
		MySQLPITR:       task.Type == model.BackupTaskTypeMySQL && backup.MySQLPITREnabled(task.ExtraConfig),
	}, nil
}

// downloadPreparedArtifact 为每个记录单独分配子目录，恢复与验证共用下载、校验及解压路径。
func downloadPreparedArtifact(ctx context.Context, provider storage.StorageProvider, cipher *codec.ConfigCipher, record *model.BackupRecord, parentTempDir string, logger *backup.ExecutionLogger) (string, error) {
	recDir, err := os.MkdirTemp(parentTempDir, fmt.Sprintf("rec-%d-*", record.ID))
	if err != nil {
		return "", fmt.Errorf("创建恢复子目录失败：%w", err)
	}
	fileName := record.FileName
	if strings.TrimSpace(fileName) == "" {
		fileName = filepath.Base(record.StoragePath)
	}
	artifactPath := filepath.Join(recDir, filepath.Base(fileName))
	logger.Infof("开始下载备份文件：%s", record.StoragePath)
	reader, err := provider.Download(ctx, record.StoragePath)
	if err != nil {
		return "", fmt.Errorf("下载备份文件失败：%w", err)
	}
	if err := writeReaderToFile(artifactPath, reader); err != nil {
		return "", fmt.Errorf("写入恢复文件失败：%w", err)
	}
	// 完整性校验：解密/解压前比对 SHA-256；早期无 checksum 的备份跳过（向后兼容）。
	if record.Checksum != "" {
		logger.Infof("校验备份完整性（SHA-256）")
		if err := verifyArtifactChecksum(artifactPath, record.Checksum); err != nil {
			return "", fmt.Errorf("完整性校验失败：%w", err)
		}
	}
	preparedPath, err := prepareBackupArtifact(cipher, artifactPath, logger)
	if err != nil {
		return "", fmt.Errorf("准备恢复文件失败：%w", err)
	}
	return preparedPath, nil
}
