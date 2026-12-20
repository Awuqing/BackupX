package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	backupcrypto "backupx/server/pkg/crypto"
	"go.uber.org/zap"
)

// AgentService 实现 Master 端 Agent 协议，提供给远程 Agent 通过 HTTP 调用。
// 所有方法使用 Agent Token 进行节点认证，避免暴露 JWT 给 Agent。
type AgentService struct {
	backupLogHub       *backup.LogHub
	nodeRepo           repository.NodeRepository
	taskRepo           repository.BackupTaskRepository
	recordRepo         repository.BackupRecordRepository
	storageRepo        repository.StorageTargetRepository
	cmdRepo            repository.AgentCommandRepository
	restoreRepo        repository.RestoreRecordRepository
	events             *EventBroadcaster
	afterRestore       func(context.Context, *model.RestoreRecord) error
	afterBackupSuccess func(context.Context, *model.BackupTask, *model.BackupRecord)
	registry           *storage.Registry
	cipher             *codec.ConfigCipher
	logger             *zap.Logger
	background         BackgroundRunner
}

func (s *AgentService) SetBackupLogHub(hub *backup.LogHub) {
	s.backupLogHub = hub
}

func (s *AgentService) SetBroadcaster(events *EventBroadcaster) {
	s.events = events
}

func (s *AgentService) SetRestoreCompletionHandler(handler func(context.Context, *model.RestoreRecord) error) {
	s.afterRestore = handler
}

func (s *AgentService) SetBackupSuccessHandler(handler func(context.Context, *model.BackupTask, *model.BackupRecord)) {
	s.afterBackupSuccess = handler
}

func NewAgentService(
	nodeRepo repository.NodeRepository,
	taskRepo repository.BackupTaskRepository,
	recordRepo repository.BackupRecordRepository,
	storageRepo repository.StorageTargetRepository,
	cmdRepo repository.AgentCommandRepository,
	cipher *codec.ConfigCipher,
	registry *storage.Registry,
) *AgentService {
	return &AgentService{
		nodeRepo:    nodeRepo,
		taskRepo:    taskRepo,
		recordRepo:  recordRepo,
		storageRepo: storageRepo,
		cmdRepo:     cmdRepo,
		registry:    registry,
		cipher:      cipher,
		logger:      zap.NewNop(),
	}
}

// SetLogger attaches the application logger used by background command
// reconciliation. The no-op default keeps the service safe in tests.
func (s *AgentService) SetLogger(logger *zap.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// SetBackgroundRunner makes the command timeout monitor part of the
// application lifecycle so shutdown waits for an in-flight reconciliation.
func (s *AgentService) SetBackgroundRunner(background BackgroundRunner) {
	s.background = background
}

// SetRestoreRepository 注入恢复记录仓储，用于命令超时时联动 restore_record 状态。
// 可选注入：未注入时恢复命令超时仅标记命令 timeout，记录需另行查验。
func (s *AgentService) SetRestoreRepository(repo repository.RestoreRecordRepository) {
	s.restoreRepo = repo
}

// AuthenticatedNode 通过 token 解析并返回节点。失败返回 401。
func (s *AgentService) AuthenticatedNode(ctx context.Context, token string) (*model.Node, error) {
	if strings.TrimSpace(token) == "" {
		return nil, apperror.Unauthorized("NODE_INVALID_TOKEN", "缺少认证令牌", nil)
	}
	node, err := s.nodeRepo.FindByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if node == nil || node.IsLocal {
		return nil, apperror.Unauthorized("NODE_INVALID_TOKEN", "无效的节点认证令牌", nil)
	}
	return node, nil
}

// AgentCommandPayload 给 Agent 返回的命令描述
type AgentCommandPayload struct {
	ID      uint            `json:"id"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

const agentReadTimeout = 15 * time.Second

// PollCommand 为指定节点拉取一条 pending 命令；无命令时返回 (nil, nil)。
func (s *AgentService) PollCommand(ctx context.Context, node *model.Node) (*AgentCommandPayload, error) {
	cmd, err := s.cmdRepo.ClaimPending(ctx, node.ID)
	if err != nil {
		return nil, err
	}
	if cmd == nil {
		return nil, nil
	}
	// 即使 Master 在等待期间重启，也不能再把已过期的连接信息发给节点。
	if (cmd.Type == model.AgentCommandTypeDiscoverDB || cmd.Type == model.AgentCommandTypeListDir) &&
		time.Since(cmd.CreatedAt) >= agentReadTimeout {
		return nil, s.cmdRepo.EndRead(ctx, cmd.ID, true)
	}
	payload, err := s.readCommand(cmd)
	if err != nil {
		now := time.Now().UTC()
		cmd.Status = model.AgentCommandStatusFailed
		cmd.ErrorMessage = "无法读取命令参数，请核对 Master 加密配置"
		cmd.CompletedAt = &now
		if _, saveErr := s.cmdRepo.CompleteDispatched(ctx, cmd); saveErr != nil {
			return nil, errors.Join(err, saveErr)
		}
		return nil, err
	}
	return &AgentCommandPayload{
		ID:      cmd.ID,
		Type:    cmd.Type,
		Payload: payload,
	}, nil
}

// AgentCommandResult Agent 上报命令执行结果
type AgentCommandResult struct {
	Success      bool            `json:"success"`
	ErrorMessage string          `json:"errorMessage,omitempty"`
	Result       json.RawMessage `json:"result,omitempty"`
}

// SubmitCommandResult 接收 Agent 上报的命令结果。
func (s *AgentService) SubmitCommandResult(ctx context.Context, node *model.Node, cmdID uint, result AgentCommandResult) error {
	cmd, err := s.cmdRepo.FindByID(ctx, cmdID)
	if err != nil {
		return err
	}
	if cmd == nil {
		return apperror.New(404, "AGENT_COMMAND_NOT_FOUND", "命令不存在", fmt.Errorf("command %d not found", cmdID))
	}
	if cmd.NodeID != node.ID {
		return apperror.Unauthorized("AGENT_COMMAND_FORBIDDEN", "命令不属于当前节点", nil)
	}
	if cmd.Type == model.AgentCommandTypeDiscoverDB {
		result = discoveryCommandResult(result)
	}
	// A failed terminal report may be retried after the command row was already
	// completed but before its linked business record was updated. Re-run that
	// idempotent convergence step so a transient database error cannot leave a
	// backup or restore record stuck in running forever.
	if cmd.Status == model.AgentCommandStatusFailed {
		if result.Success {
			return nil
		}
		return s.failLinkedRecord(ctx, cmd, agentCommandFailureMessage(result.ErrorMessage))
	}
	now := time.Now().UTC()
	if result.Success {
		cmd.Status = model.AgentCommandStatusSucceeded
	} else {
		cmd.Status = model.AgentCommandStatusFailed
	}
	cmd.ErrorMessage = result.ErrorMessage
	if len(result.Result) > 0 {
		cmd.Result = string(result.Result)
	}
	cmd.CompletedAt = &now
	completed, err := s.cmdRepo.CompleteDispatched(ctx, cmd)
	if err != nil || !completed || result.Success {
		return err
	}
	persistCtx, cancel := finalizationContext(ctx)
	defer cancel()
	return s.failLinkedRecord(persistCtx, cmd, agentCommandFailureMessage(result.ErrorMessage))
}

func agentCommandFailureMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return "Agent 命令执行失败"
	}
	return "Agent 命令执行失败：" + message
}

// AgentTaskSpec 给 Agent 返回的任务规格，包含解密后的存储配置，供 Agent 直接执行。
// 敏感信息：此接口仅供 Agent 调用（token 认证），避免通过公共 API 泄露。
type AgentTaskSpec struct {
	RecordStartedAt *time.Time                 `json:"recordStartedAt,omitempty"`
	MySQLPITR       bool                       `json:"mysqlPitr"`
	MySQLBase       *backup.MySQLCheckpoint    `json:"mysqlBase,omitempty"`
	BaseRecordID    uint                       `json:"baseRecordId,omitempty"`
	TaskID          uint                       `json:"taskId"`
	Name            string                     `json:"name"`
	Type            string                     `json:"type"`
	SourcePath      string                     `json:"sourcePath,omitempty"`
	SourcePaths     string                     `json:"sourcePaths,omitempty"`
	ExcludePatterns string                     `json:"excludePatterns,omitempty"`
	DBHost          string                     `json:"dbHost,omitempty"`
	DBPort          int                        `json:"dbPort,omitempty"`
	DBUser          string                     `json:"dbUser,omitempty"`
	DBPassword      string                     `json:"dbPassword,omitempty"`
	DBName          string                     `json:"dbName,omitempty"`
	DBPath          string                     `json:"dbPath,omitempty"`
	ExtraConfig     string                     `json:"extraConfig,omitempty"`
	Compression     string                     `json:"compression"`
	EncryptionKey   string                     `json:"encryptionKey,omitempty"`
	Encrypt         bool                       `json:"encrypt"`
	StorageTargets  []AgentStorageTargetConfig `json:"storageTargets"`
}

// AgentStorageTargetConfig 存储目标配置（已解密）
type AgentStorageTargetConfig struct {
	ID             uint            `json:"id"`
	Disabled       bool            `json:"disabled,omitempty"`
	RemainingBytes *int64          `json:"remainingBytes,omitempty"`
	Type           string          `json:"type"`
	Name           string          `json:"name"`
	Config         json.RawMessage `json:"config"`
	TransferMode   string          `json:"transferMode"`
}

// GetTaskSpec 返回 Agent 执行任务所需的完整规格。
func (s *AgentService) GetTaskSpec(ctx context.Context, node *model.Node, taskID uint, recordIDs ...uint) (*AgentTaskSpec, error) {
	task, err := s.taskRepo.FindByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, apperror.New(404, "BACKUP_TASK_NOT_FOUND", "任务不存在", nil)
	}
	if node == nil || node.ID == 0 || node.IsLocal || !taskAllowsExecutionNode(task, node) {
		return nil, apperror.Unauthorized("BACKUP_TASK_FORBIDDEN", "当前节点已不属于任务的执行范围", nil)
	}
	var record *model.BackupRecord
	var recordStartedAt *time.Time
	var reviewed *time.Time
	if len(recordIDs) == 1 && recordIDs[0] != 0 {
		record, err = s.recordRepo.FindByID(ctx, recordIDs[0])
		if err != nil {
			return nil, err
		}
		if record == nil || record.TaskID != taskID || !recordBelongsToNode(record, node.ID) || record.Status != model.BackupRecordStatusRunning {
			return nil, apperror.Unauthorized("BACKUP_RECORD_FORBIDDEN", "备份记录不属于当前节点的运行任务", nil)
		}
		recordStartedAt = &record.StartedAt
		reviewed = record.TaskUpdatedAt
	} else {
		// 旧版 Agent 不传记录号，也必须存在分配给它的运行中记录。
		active, lookupErr := s.recordRepo.FindRunningByTaskAndNode(ctx, task.ID, node.ID)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if active == nil {
			return nil, apperror.Unauthorized("BACKUP_RECORD_FORBIDDEN", "当前节点没有该任务的运行记录", nil)
		}
		reviewed = active.TaskUpdatedAt
	}
	if reviewed != nil && !task.UpdatedAt.Equal(*reviewed) {
		return nil, apperror.Conflict("BACKUP_TASK_CHANGED", "任务在排队后已变更，请核对配置后重新运行", nil)
	}
	if err := validateDatabaseScope(task.Type, task.DBName); err != nil {
		return nil, err
	}
	encryptionKey := ""
	if task.Encrypt {
		if record == nil {
			return nil, apperror.BadRequest("AGENT_ENCRYPTION_RECORD_REQUIRED", "加密备份需要升级 Agent 并指定备份记录", nil)
		}
		encryptionKey = hex.EncodeToString(backupcrypto.RecordKey(s.cipher.Key(), record.ID))
	}
	// 解密数据库密码（若有）
	dbPassword := ""
	if task.DBPasswordCiphertext != "" {
		plain, decErr := s.cipher.Decrypt(task.DBPasswordCiphertext)
		if decErr != nil {
			return nil, fmt.Errorf("decrypt db password: %w", decErr)
		}
		dbPassword = string(plain)
	}
	// 解密存储目标配置
	targets := collectTargetIDs(task)
	storageTargets := make([]AgentStorageTargetConfig, 0, len(targets))
	var usage map[uint]int64
	enabledTargets := 0
	for _, tid := range targets {
		target, err := loadStorageTarget(ctx, s.storageRepo, tid)
		if err != nil {
			return nil, err
		}
		if !target.Enabled {
			// 保留逐目标失败结果，不下发类型、传输路径和连接凭据。
			storageTargets = append(storageTargets, AgentStorageTargetConfig{ID: target.ID, Name: target.Name, Disabled: true})
			continue
		}
		enabledTargets++
		configRaw, err := s.cipher.Decrypt(target.ConfigCiphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt storage config: %w", err)
		}
		configRaw, err = storage.ConfigForAgent(configRaw)
		if err != nil {
			return nil, err
		}
		transferMode := storage.TransferModeDirect
		if strings.EqualFold(target.Type, storage.TypeLocalDisk) {
			var localConfig storage.LocalDiskConfig
			if err := json.Unmarshal(configRaw, &localConfig); err != nil {
				return nil, fmt.Errorf("decode local disk config: %w", err)
			}
			if localConfig.MasterRelay {
				transferMode = storage.TransferModeMasterRelay
			}
		}
		// 直传按拉取任务时的可用额度校验。中转上传在 Master 接收文件时查询。
		var remaining *int64
		if transferMode == storage.TransferModeDirect && target.QuotaBytes > 0 {
			if usage == nil {
				usage, err = storageUsageSnapshot(ctx, s.recordRepo)
				if err != nil {
					return nil, apperror.Internal("BACKUP_STORAGE_USAGE_FAILED", "无法读取存储目标用量", err)
				}
			}
			available := max(target.QuotaBytes-usage[target.ID], 0)
			remaining = &available
		}
		storageTargets = append(storageTargets, AgentStorageTargetConfig{
			ID:             target.ID,
			RemainingBytes: remaining,
			Type:           target.Type,
			Name:           target.Name,
			Config:         json.RawMessage(configRaw),
			TransferMode:   transferMode,
		})
	}
	if enabledTargets == 0 {
		return nil, apperror.BadRequest("BACKUP_STORAGE_TARGET_DISABLED", "没有启用的存储目标，请先检查备份任务", nil)
	}
	baseID, mysqlBase, err := resolveMySQLBase(ctx, s.recordRepo, task, node.ID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if baseID > 0 {
		if record == nil {
			return nil, apperror.BadRequest("MYSQL_PITR_INVALID", "PITR 需要升级 Agent 并指定备份记录", nil)
		}
		updated, err := s.recordRepo.ReserveBase(ctx, record.ID, baseID, model.BackupKindBinlog)
		if err != nil {
			return nil, err
		}
		if !updated {
			return nil, apperror.Conflict("BACKUP_BASE_UNAVAILABLE", "全量基线已不可用或备份记录已结束", nil)
		}
	}
	return &AgentTaskSpec{
		RecordStartedAt: recordStartedAt,
		MySQLPITR:       task.Type == model.BackupTaskTypeMySQL && backup.MySQLPITREnabled(task.ExtraConfig),
		MySQLBase:       mysqlBase, BaseRecordID: baseID,
		TaskID:          task.ID,
		Name:            task.Name,
		Type:            task.Type,
		SourcePath:      task.SourcePath,
		SourcePaths:     task.SourcePaths,
		ExcludePatterns: task.ExcludePatterns,
		DBHost:          task.DBHost,
		DBPort:          task.DBPort,
		DBUser:          task.DBUser,
		DBPassword:      dbPassword,
		DBName:          task.DBName,
		DBPath:          task.DBPath,
		ExtraConfig:     task.ExtraConfig,
		Compression:     task.Compression,
		Encrypt:         task.Encrypt,
		EncryptionKey:   encryptionKey,
		StorageTargets:  storageTargets,
	}, nil
}

// UploadArtifact receives a remote Agent artifact as a stream and writes it
// with a provider created on the Master. The first supported use is local_disk,
// whose configured path belongs to the Master rather than the source Agent.
func (s *AgentService) UploadArtifact(ctx context.Context, node *model.Node, recordID, targetID uint, objectKey string, size int64, checksum string, reader io.Reader) error {
	if node == nil || reader == nil || s.registry == nil {
		return apperror.BadRequest("AGENT_ARTIFACT_INVALID", "中转上传参数不完整", nil)
	}
	record, err := s.recordRepo.FindByID(ctx, recordID)
	if err != nil {
		return err
	}
	if record == nil {
		return apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "记录不存在", nil)
	}
	task, err := s.taskRepo.FindByID(ctx, record.TaskID)
	if err != nil {
		return err
	}
	if task == nil || !recordBelongsToNode(record, node.ID) {
		return apperror.Unauthorized("BACKUP_RECORD_FORBIDDEN", "记录不属于当前节点", nil)
	}
	if isBackupRecordTerminal(record.Status) {
		return apperror.BadRequest("BACKUP_RECORD_TERMINAL", "备份记录已结束，不能继续上传产物", nil)
	}
	allowedTarget := false
	for _, configuredTargetID := range collectTargetIDs(task) {
		if configuredTargetID == targetID {
			allowedTarget = true
			break
		}
	}
	if !allowedTarget {
		return apperror.Unauthorized("BACKUP_STORAGE_TARGET_FORBIDDEN", "存储目标不属于该任务", nil)
	}
	target, err := s.storageRepo.FindByID(ctx, targetID)
	if err != nil {
		return err
	}
	if target == nil || !strings.EqualFold(target.Type, storage.TypeLocalDisk) {
		return apperror.BadRequest("AGENT_ARTIFACT_RELAY_UNSUPPORTED", "仅 Master 本地磁盘目标需要中转上传", nil)
	}
	if err := checkWriteTarget(target); err != nil {
		return err
	}
	configMap := map[string]any{}
	if err := s.cipher.DecryptJSON(target.ConfigCiphertext, &configMap); err != nil {
		return fmt.Errorf("decrypt storage config: %w", err)
	}
	masterRelay, _ := configMap["masterRelay"].(bool)
	if !masterRelay {
		return apperror.BadRequest("AGENT_ARTIFACT_RELAY_UNSUPPORTED", "该本地磁盘目标配置为 Agent 直接写入", nil)
	}
	cleanKey, keyErr := s.validateArtifactKey(record, task, objectKey, true)
	if keyErr != nil {
		return keyErr
	}
	checksum = strings.TrimSpace(checksum)
	checksumBytes, checksumErr := hex.DecodeString(checksum)
	if size < 0 || size == math.MaxInt64 || checksumErr != nil || len(checksumBytes) != sha256.Size {
		return apperror.BadRequest("AGENT_ARTIFACT_INVALID", "中转上传需要有效的大小和 SHA-256", checksumErr)
	}
	if err := checkTargetQuota(ctx, s.recordRepo, target, 0, size); err != nil {
		return err
	}
	provider, err := s.registry.Create(ctx, target.Type, configMap)
	if err != nil {
		return fmt.Errorf("create master relay provider: %w", err)
	}
	defer closeStorage(ctx, provider, s.logger)
	limited := io.LimitReader(reader, size+1)
	hashed := newHashingReader(limited)
	metadata := map[string]string{
		"taskId":       fmt.Sprintf("%d", task.ID),
		"recordId":     fmt.Sprintf("%d", record.ID),
		"sourceNodeId": fmt.Sprintf("%d", node.ID),
		"transferMode": storage.TransferModeMasterRelay,
	}
	if err := provider.Upload(ctx, cleanKey, hashed, size, metadata); err != nil {
		return errors.Join(fmt.Errorf("relay artifact to master storage: %w", err), provider.Delete(ctx, cleanKey))
	}
	if hashed.n != size || !strings.EqualFold(hashed.Sum(), checksum) {
		deleteErr := provider.Delete(ctx, cleanKey)
		return errors.Join(fmt.Errorf("relayed artifact integrity mismatch: received %d of %d bytes", hashed.n, size), deleteErr)
	}
	return nil
}

// 当前节点必须仍是固定执行节点或仍属于任务选用的节点池。nil 表示默认的本机 Master。
func taskAllowsExecutionNode(task *model.BackupTask, node *model.Node) bool {
	if tag := strings.TrimSpace(task.NodePoolTag); tag != "" {
		return task.NodeID == 0 && node.HasLabel(tag)
	}
	if task.NodeID == 0 {
		return node == nil || node.IsLocal
	}
	return node != nil && task.NodeID == node.ID
}

// AgentRecordUpdate Agent 上报备份记录的最终状态。
type AgentRecordUpdate struct {
	MySQLCheckpoint      *backup.MySQLCheckpoint   `json:"mysqlCheckpoint,omitempty"`
	BaseRecordID         uint                      `json:"baseRecordId,omitempty"`
	Status               string                    `json:"status"` // running | success | failed
	FileName             string                    `json:"fileName,omitempty"`
	FileSize             int64                     `json:"fileSize,omitempty"`
	Checksum             string                    `json:"checksum,omitempty"`
	StoragePath          string                    `json:"storagePath,omitempty"`
	StorageTargetID      uint                      `json:"storageTargetId,omitempty"`
	StorageTransferMode  string                    `json:"storageTransferMode,omitempty"`
	StorageUploadResults []StorageUploadResultItem `json:"storageUploadResults,omitempty"`
	ErrorMessage         string                    `json:"errorMessage,omitempty"`
	LogAppend            string                    `json:"logAppend,omitempty"` // 增量日志，追加到 record.log_content
}

// UpdateRecord 更新备份记录的状态/日志。Agent 在执行过程中可多次调用。
func (s *AgentService) UpdateRecord(ctx context.Context, node *model.Node, recordID uint, update AgentRecordUpdate) error {
	record, err := s.recordRepo.FindExecution(ctx, recordID)
	if err != nil {
		return err
	}
	if record == nil {
		return apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "记录不存在", nil)
	}
	task, err := s.taskRepo.FindByID(ctx, record.TaskID)
	if err != nil {
		return err
	}
	if task == nil || !recordBelongsToNode(record, node.ID) {
		return apperror.Unauthorized("BACKUP_RECORD_FORBIDDEN", "记录不属于当前节点", nil)
	}
	if isBackupRecordTerminal(record.Status) {
		return nil
	}
	allowedTargets := make(map[uint]struct{})
	for _, targetID := range collectTargetIDs(task) {
		allowedTargets[targetID] = struct{}{}
	}
	targetCache := make(map[uint]*model.StorageTarget)
	validateTransferMode := func(targetID uint, transferMode string) (string, error) {
		if _, ok := allowedTargets[targetID]; !ok {
			return "", apperror.Unauthorized("BACKUP_STORAGE_TARGET_FORBIDDEN", "存储目标不属于该任务", nil)
		}
		target := targetCache[targetID]
		if target == nil {
			var findErr error
			target, findErr = s.storageRepo.FindByID(ctx, targetID)
			if findErr != nil {
				return "", findErr
			}
			if target == nil {
				return "", apperror.BadRequest("BACKUP_STORAGE_TARGET_INVALID", "存储目标不存在", nil)
			}
			targetCache[targetID] = target
		}
		expectedMode := storage.TransferModeDirect
		if strings.EqualFold(target.Type, storage.TypeLocalDisk) {
			var localConfig storage.LocalDiskConfig
			if err := s.cipher.DecryptJSON(target.ConfigCiphertext, &localConfig); err != nil {
				return "", fmt.Errorf("decrypt storage config: %w", err)
			}
			if localConfig.MasterRelay {
				expectedMode = storage.TransferModeMasterRelay
			}
		}
		if transferMode != "" && transferMode != expectedMode {
			return "", apperror.BadRequest("AGENT_STORAGE_TRANSFER_MODE_INVALID", "Agent 上报的存储传输模式与目标配置不一致", nil)
		}
		return expectedMode, nil
	}
	selectedTransferMode := ""
	if update.StorageTargetID > 0 {
		if _, ok := allowedTargets[update.StorageTargetID]; !ok {
			return apperror.Unauthorized("BACKUP_STORAGE_TARGET_FORBIDDEN", "存储目标不属于该任务", nil)
		}
		var modeErr error
		selectedTransferMode, modeErr = validateTransferMode(update.StorageTargetID, update.StorageTransferMode)
		if modeErr != nil {
			return modeErr
		}
	} else if update.StorageTransferMode != "" {
		return apperror.BadRequest("AGENT_STORAGE_TRANSFER_MODE_INVALID", "传输模式缺少对应的存储目标", nil)
	}
	for index := range update.StorageUploadResults {
		result := &update.StorageUploadResults[index]
		expectedMode, err := validateTransferMode(result.StorageTargetID, result.TransferMode)
		if err != nil {
			return err
		}
		if result.FileSize < 0 || (result.Status != "" && result.Status != "success" && result.Status != "failed") {
			return apperror.BadRequest("AGENT_ARTIFACT_INVALID", "Agent 上报的存储结果无效", nil)
		}
		if result.StoragePath != "" {
			normalizedPath, err := s.validateArtifactKey(record, task, result.StoragePath, expectedMode == storage.TransferModeMasterRelay)
			if err != nil {
				return err
			}
			result.StoragePath = normalizedPath
		}
		result.TransferMode = expectedMode
	}
	if update.StoragePath != "" {
		if update.StorageTargetID == 0 {
			return apperror.BadRequest("AGENT_ARTIFACT_INVALID_PATH", "存储路径缺少对应的存储目标", nil)
		}
		cleanStoragePath, err := s.validateArtifactKey(record, task, update.StoragePath, selectedTransferMode == storage.TransferModeMasterRelay)
		if err != nil {
			return err
		}
		if update.FileName != "" && path.Base(cleanStoragePath) != update.FileName {
			return apperror.BadRequest("AGENT_ARTIFACT_INVALID_PATH", "Agent 上报的文件名与存储路径不一致", nil)
		}
		update.StoragePath = cleanStoragePath
	}
	if update.Status != "" && update.Status != model.BackupRecordStatusRunning && update.Status != model.BackupRecordStatusSuccess && update.Status != model.BackupRecordStatusFailed {
		return apperror.BadRequest("BACKUP_RECORD_STATUS_INVALID", "Agent 上报的备份状态无效", nil)
	}
	if update.FileSize < 0 || (update.FileName != "" && (path.Base(update.FileName) != update.FileName || strings.Contains(update.FileName, "\\"))) {
		return apperror.BadRequest("AGENT_ARTIFACT_INVALID", "Agent 上报的备份文件信息无效", nil)
	}
	if update.Checksum != "" {
		checksumBytes, checksumErr := hex.DecodeString(strings.TrimSpace(update.Checksum))
		if checksumErr != nil || len(checksumBytes) != sha256.Size {
			return apperror.BadRequest("AGENT_ARTIFACT_INVALID", "Agent 上报的 SHA-256 无效", checksumErr)
		}
		update.Checksum = strings.ToLower(strings.TrimSpace(update.Checksum))
	}
	if update.Status == model.BackupRecordStatusSuccess && task.Type == model.BackupTaskTypeMySQL && backup.MySQLPITREnabled(task.ExtraConfig) && update.MySQLCheckpoint == nil {
		return apperror.BadRequest("MYSQL_PITR_INVALID", "Agent 未上报 PITR 元数据，请升级 Agent", nil)
	}
	if update.Status == model.BackupRecordStatusSuccess && task.Encrypt && !strings.HasSuffix(strings.ToLower(update.FileName), ".enc") {
		return apperror.BadRequest("AGENT_ENCRYPTION_REQUIRED", "加密任务不能上报未加密产物", nil)
	}
	patch := &model.BackupRecord{
		ID: record.ID, Status: record.Status, FileName: update.FileName, FileSize: update.FileSize,
		Checksum: update.Checksum, StoragePath: update.StoragePath, StorageTargetID: update.StorageTargetID,
		StorageTransferMode: selectedTransferMode, ErrorMessage: update.ErrorMessage,
	}
	if update.MySQLCheckpoint != nil {
		checkpoint := update.MySQLCheckpoint
		if task.Type != model.BackupTaskTypeMySQL || !backup.MySQLPITREnabled(task.ExtraConfig) {
			return apperror.BadRequest("MYSQL_PITR_INVALID", "任务未启用 MySQL PITR", nil)
		}
		if err := checkpoint.Validate(); err != nil {
			return apperror.BadRequest("MYSQL_PITR_INVALID", err.Error(), err)
		}
		if checkpoint.Source != backup.MySQLSource(backup.DatabaseSpec{Host: task.DBHost, Port: task.DBPort}) {
			return apperror.BadRequest("MYSQL_PITR_INVALID", "MySQL 数据源不匹配", nil)
		}
		if !checkpoint.Full {
			base, err := s.recordRepo.FindByID(ctx, update.BaseRecordID)
			if err != nil {
				return err
			}
			if base == nil || base.TaskID != task.ID || base.NodeID != record.NodeID || base.Status != model.BackupRecordStatusSuccess || base.BackupKind != model.BackupKindFull {
				return apperror.BadRequest("MYSQL_PITR_INVALID", "MySQL 基线不存在或不匹配", nil)
			}
			var metadata backup.MySQLCheckpoint
			if err := json.Unmarshal([]byte(base.MySQLCheckpoint), &metadata); err != nil {
				return err
			}
			if metadata.ServerUUID != checkpoint.ServerUUID || metadata.StartFile != checkpoint.StartFile || metadata.StartPosition != checkpoint.StartPosition || !metadata.BaselineAt.Equal(checkpoint.BaselineAt) {
				return apperror.BadRequest("MYSQL_PITR_INVALID", "MySQL 日志与基线不匹配", nil)
			}
			patch.BackupKind, patch.BaseRecordID = model.BackupKindBinlog, base.ID
		} else {
			patch.BackupKind, patch.BaseRecordID = model.BackupKindFull, 0
		}
		metadata, err := json.Marshal(checkpoint)
		if err != nil {
			return err
		}
		patch.MySQLCheckpoint = string(metadata)
	}
	if update.Status != "" {
		patch.Status = update.Status
	}
	if len(update.StorageUploadResults) > 0 {
		resultsJSON, err := json.Marshal(update.StorageUploadResults)
		if err != nil {
			return fmt.Errorf("marshal storage upload results: %w", err)
		}
		patch.StorageUploadResults = string(resultsJSON)
	}
	if isBackupRecordTerminal(patch.Status) {
		now := time.Now().UTC()
		patch.CompletedAt = &now
		patch.DurationSeconds = int(now.Sub(record.StartedAt).Seconds())
	}
	updated, err := s.recordRepo.UpdateRunning(ctx, patch, update.LogAppend)
	if err != nil || !updated {
		return err
	}
	appendAgentLogs(s.backupLogHub, record.ID, update.LogAppend)
	if isBackupRecordTerminal(patch.Status) {
		record.Status = patch.Status
		record.Task.Name = task.Name
		if s.backupLogHub != nil {
			s.backupLogHub.Complete(record.ID, record.Status)
		}
		persistCtx, cancel := finalizationContext(ctx)
		defer cancel()
		// 即使摘要更新失败，也要处理这次已经落库的成功回执。后续重报会被终态检查拦下。
		completionErr := publishBackupCompletion(persistCtx, s.taskRepo, s.events, record)
		if record.Status == model.BackupRecordStatusSuccess && s.afterBackupSuccess != nil {
			// 终态回调需要完整、已提交的存储位置，可能由此前的上报写入。
			record, err := s.recordRepo.FindByID(persistCtx, recordID)
			if err != nil {
				return errors.Join(completionErr, fmt.Errorf("read completed backup: %w", err))
			}
			if record == nil || record.Status != model.BackupRecordStatusSuccess {
				return completionErr
			}
			// 旧版 Agent 直写的对象可能不在记录专属路径下，避免自动镜像其他记录的对象。
			snapshot := *task
			if snapshot.ReplicationTargetIDs != "" && record.StoragePath != backup.BuildRecordStorageKey(task.Type, record.StartedAt, record.ID, path.Base(record.StoragePath)) {
				snapshot.ReplicationTargetIDs = ""
				s.logger.Warn("skipped automatic replication outside record namespace", zap.Uint("backup_record_id", record.ID))
			}
			s.afterBackupSuccess(persistCtx, &snapshot, record)
		}
		return completionErr
	}
	return nil
}

func (s *AgentService) validateArtifactKey(record *model.BackupRecord, task *model.BackupTask, objectKey string, requireRecordNamespace bool) (string, error) {
	if record == nil || task == nil {
		return "", apperror.BadRequest("AGENT_ARTIFACT_INVALID_PATH", "无法确认中转对象归属", nil)
	}
	rawKey := objectKey
	cleanKey := path.Clean(rawKey)
	fileName := path.Base(cleanKey)
	if rawKey == "" || strings.TrimSpace(rawKey) != rawKey || cleanKey == "." || path.IsAbs(cleanKey) || strings.HasPrefix(cleanKey, "../") || cleanKey != rawKey || strings.Contains(rawKey, "\\") || fileName == "." || fileName == "/" {
		return "", apperror.BadRequest("AGENT_ARTIFACT_INVALID_PATH", "中转上传对象路径不安全", nil)
	}
	expectedKey := backup.BuildRecordStorageKey(task.Type, record.StartedAt, record.ID, fileName)
	if requireRecordNamespace {
		legacyKey := backup.BuildStorageKey(task.Type, record.StartedAt, fileName)
		if cleanKey != expectedKey && cleanKey != legacyKey {
			return "", apperror.BadRequest("AGENT_ARTIFACT_INVALID_PATH", "中转上传对象不属于当前备份记录", nil)
		}
		return expectedKey, nil
	}
	return cleanKey, nil
}

func recordBelongsToNode(record *model.BackupRecord, nodeID uint) bool {
	// node_id=0 是本机记录，不随任务改绑而转交给新 Agent。
	return nodeID != 0 && record.NodeID == nodeID
}

func isBackupRecordTerminal(status string) bool {
	return status == model.BackupRecordStatusSuccess || status == model.BackupRecordStatusFailed
}

// EnqueueCommand Master 端调用：给指定节点插入一条待执行命令。
// 返回命令 ID。
func (s *AgentService) EnqueueCommand(ctx context.Context, nodeID uint, cmdType string, payload any) (uint, error) {
	if nodeID == 0 {
		return 0, errors.New("nodeID is required")
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("marshal payload: %w", err)
	}
	cmd := &model.AgentCommand{
		NodeID: nodeID,
		Type:   cmdType,
		Status: model.AgentCommandStatusPending,
	}
	if err := s.protectCommand(cmd, payloadBytes); err != nil {
		return 0, err
	}
	if err := s.cmdRepo.Create(ctx, cmd); err != nil {
		return 0, err
	}
	return cmd.ID, nil
}

// WaitForCommandResult 同步等待指定命令完成（用于 list_dir 这类 RPC 式调用）。
// timeout 为 0 表示不限，建议传 10~30s。
func (s *AgentService) WaitForCommandResult(ctx context.Context, cmdID uint, timeout time.Duration) (_ *model.AgentCommand, err error) {
	deadline := time.Now().Add(timeout)
	expired := false
	// 请求退出时清理尚未完成的查询。仓库只更新活动的读取命令，保留并发写入的终态。
	defer func() {
		if err == nil {
			return
		}
		cleanupCtx, cancel := finalizationContext(ctx)
		defer cancel()
		if endErr := s.cmdRepo.EndRead(cleanupCtx, cmdID, expired || errors.Is(ctx.Err(), context.DeadlineExceeded)); endErr != nil {
			err = errors.Join(err, endErr)
		}
	}()
	for {
		cmd, err := s.cmdRepo.FindByID(ctx, cmdID)
		if err != nil {
			return nil, err
		}
		if cmd == nil {
			return nil, apperror.New(404, "AGENT_COMMAND_NOT_FOUND", "命令不存在", nil)
		}
		switch cmd.Status {
		case model.AgentCommandStatusSucceeded, model.AgentCommandStatusFailed, model.AgentCommandStatusTimeout, model.AgentCommandStatusCanceled:
			return cmd, nil
		}
		wait := 300 * time.Millisecond
		if timeout > 0 {
			wait = min(wait, time.Until(deadline))
			if wait <= 0 {
				expired = true
				return nil, apperror.New(504, "AGENT_COMMAND_TIMEOUT", "等待 Agent 响应超时", nil)
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// StartCommandTimeoutMonitor 启动后台定时任务，把超时命令标记为 timeout。
// 对于 run_task / restore_record 命令，同时把关联的 BackupRecord / RestoreRecord
// 标记为 failed，避免 Agent 离线/崩溃时记录永远卡在 running。
func (s *AgentService) StartCommandTimeoutMonitor(ctx context.Context, interval time.Duration, timeout time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	monitor := func(runCtx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				threshold := time.Now().UTC().Add(-timeout)
				s.processStaleCommands(runCtx, threshold)
			}
		}
	}
	if s.background != nil {
		if !s.background.Go(monitor) {
			s.logger.Warn("agent command timeout monitor not started: application is shutting down")
		}
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	go monitor(ctx)
}

// processStaleCommands 扫描已超时的 pending/dispatched 命令并联动关联记录。
// 流程：先取超时候选 → 条件式把命令置为 timeout → 对抢到的命令联动 backup/restore 记录。
// 单条失败不影响后续处理。
func (s *AgentService) processStaleCommands(ctx context.Context, threshold time.Time) {
	commands, err := s.cmdRepo.ListStaleActive(ctx, threshold)
	if err != nil {
		s.logger.Error("list stale agent commands failed", zap.Error(err))
		return
	}
	if len(commands) == 0 {
		return
	}
	for i := range commands {
		cmd := commands[i]
		stillActive, activeErr := s.commandStillActive(ctx, &cmd, threshold)
		if activeErr != nil {
			s.logger.Warn("check stale agent command activity failed",
				zap.Uint("command_id", cmd.ID),
				zap.String("command_type", cmd.Type),
				zap.Error(activeErr))
			continue
		}
		if stillActive {
			continue
		}
		now := time.Now().UTC()
		cmd.Status = model.AgentCommandStatusTimeout
		cmd.ErrorMessage = "agent did not report result before timeout"
		cmd.CompletedAt = &now
		timedOut, err := s.cmdRepo.TimeoutActive(ctx, &cmd)
		if err != nil {
			s.logger.Error("mark agent command timed out failed",
				zap.Uint("command_id", cmd.ID),
				zap.String("command_type", cmd.Type),
				zap.Error(err))
			continue
		}
		if !timedOut {
			continue
		}
		persistCtx, cancel := finalizationContext(ctx)
		failErr := s.failLinkedRecord(persistCtx, &cmd)
		cancel()
		if failErr != nil {
			s.logger.Error("mark timed-out agent command record failed",
				zap.Uint("command_id", cmd.ID),
				zap.String("command_type", cmd.Type),
				zap.Error(failErr))
		}
	}
}

// commandStillActive 用关联记录状态、记录更新时间和节点心跳作为长任务续租信号。
// 仅 run_task / restore_record 允许续租，避免短 RPC 命令被在线节点长期保留。
func (s *AgentService) commandStillActive(ctx context.Context, cmd *model.AgentCommand, threshold time.Time) (bool, error) {
	if cmd.Status != model.AgentCommandStatusDispatched {
		return false, nil
	}
	switch cmd.Type {
	case model.AgentCommandTypeRunTask:
		var payload struct {
			RecordID uint `json:"recordId"`
		}
		if err := json.Unmarshal([]byte(cmd.Payload), &payload); err != nil || payload.RecordID == 0 {
			return false, nil
		}
		record, err := s.recordRepo.FindByID(ctx, payload.RecordID)
		if err != nil {
			return false, fmt.Errorf("find backup record %d: %w", payload.RecordID, err)
		}
		if record == nil || record.Status != model.BackupRecordStatusRunning {
			return false, nil
		}
		nodeActive, err := s.nodeRecentlySeen(ctx, cmd.NodeID, threshold)
		if err != nil {
			return false, err
		}
		return nodeActive || record.UpdatedAt.After(threshold), nil
	case model.AgentCommandTypeRestoreRecord:
		if s.restoreRepo == nil {
			return false, nil
		}
		var payload struct {
			RestoreRecordID uint `json:"restoreRecordId"`
		}
		if err := json.Unmarshal([]byte(cmd.Payload), &payload); err != nil || payload.RestoreRecordID == 0 {
			return false, nil
		}
		restore, err := s.restoreRepo.FindByID(ctx, payload.RestoreRecordID)
		if err != nil {
			return false, fmt.Errorf("find restore record %d: %w", payload.RestoreRecordID, err)
		}
		if restore == nil || restore.Status != model.RestoreRecordStatusRunning {
			return false, nil
		}
		nodeActive, err := s.nodeRecentlySeen(ctx, cmd.NodeID, threshold)
		if err != nil {
			return false, err
		}
		return nodeActive || restore.UpdatedAt.After(threshold), nil
	default:
		return false, nil
	}
}

func (s *AgentService) nodeRecentlySeen(ctx context.Context, nodeID uint, threshold time.Time) (bool, error) {
	node, err := s.nodeRepo.FindByID(ctx, nodeID)
	if err != nil {
		return false, fmt.Errorf("find agent node %d: %w", nodeID, err)
	}
	if node == nil {
		return false, nil
	}
	return node.Status == model.NodeStatusOnline && node.LastSeen.After(threshold), nil
}

// failLinkedRecord 根据命令类型把关联记录标记为 failed。
// 只对仍然处于 running 状态的记录生效，避免覆盖已完成的结果。
func (s *AgentService) failLinkedRecord(ctx context.Context, cmd *model.AgentCommand, messages ...string) error {
	failureMessage := "Agent 未在超时前回传状态（节点可能已离线或崩溃）"
	if len(messages) > 0 && strings.TrimSpace(messages[0]) != "" {
		failureMessage = strings.TrimSpace(messages[0])
	}
	switch cmd.Type {
	case model.AgentCommandTypeRunTask:
		var payload struct {
			RecordID uint `json:"recordId"`
		}
		if err := json.Unmarshal([]byte(cmd.Payload), &payload); err != nil {
			return fmt.Errorf("decode run_task payload: %w", err)
		}
		if payload.RecordID == 0 {
			return errors.New("run_task payload has no recordId")
		}
		record, err := s.recordRepo.FindByID(ctx, payload.RecordID)
		if err != nil {
			return fmt.Errorf("find backup record %d: %w", payload.RecordID, err)
		}
		if record == nil || record.Status != model.BackupRecordStatusRunning {
			return nil
		}
		completedAt := time.Now().UTC()
		record.Status = model.BackupRecordStatusFailed
		record.ErrorMessage = failureMessage
		record.CompletedAt = &completedAt
		record.DurationSeconds = int(completedAt.Sub(record.StartedAt).Seconds())
		updated, err := s.recordRepo.UpdateRunning(ctx, &model.BackupRecord{
			ID: record.ID, Status: record.Status, CompletedAt: record.CompletedAt,
			ErrorMessage: record.ErrorMessage, DurationSeconds: record.DurationSeconds,
		}, "")
		if err != nil {
			return fmt.Errorf("update backup record %d: %w", record.ID, err)
		}
		if !updated {
			return nil
		}
		if s.backupLogHub != nil {
			s.backupLogHub.Complete(record.ID, record.Status)
		}
		return publishBackupCompletion(ctx, s.taskRepo, s.events, record)
	case model.AgentCommandTypeRestoreRecord:
		if s.restoreRepo == nil {
			return errors.New("restore record repository is not configured")
		}
		var payload struct {
			RestoreRecordID uint `json:"restoreRecordId"`
		}
		if err := json.Unmarshal([]byte(cmd.Payload), &payload); err != nil {
			return fmt.Errorf("decode restore_record payload: %w", err)
		}
		if payload.RestoreRecordID == 0 {
			return errors.New("restore_record payload has no restoreRecordId")
		}
		restore, err := s.restoreRepo.FindByID(ctx, payload.RestoreRecordID)
		if err != nil {
			return fmt.Errorf("find restore record %d: %w", payload.RestoreRecordID, err)
		}
		if restore == nil || restore.Status != model.RestoreRecordStatusRunning {
			return nil
		}
		completedAt := time.Now().UTC()
		restore.Status = model.RestoreRecordStatusFailed
		restore.ErrorMessage = failureMessage
		restore.CompletedAt = &completedAt
		restore.DurationSeconds = int(completedAt.Sub(restore.StartedAt).Seconds())
		updated, err := s.restoreRepo.UpdateRunning(ctx, restore, "")
		if err != nil {
			return fmt.Errorf("update restore record %d: %w", restore.ID, err)
		}
		if updated && s.afterRestore != nil {
			return s.afterRestore(ctx, restore)
		}
	}
	return nil
}

// AgentSelfStatus 是 /api/v1/agent/self 端点返回给 Agent 的轻量状态摘要。
type AgentSelfStatus struct {
	ID       uint      `json:"id"`
	Name     string    `json:"name"`
	Status   string    `json:"status"`
	LastSeen time.Time `json:"lastSeen"`
}

// SelfStatus 返回 Agent token 所属节点的当前状态，供安装脚本末尾探活。
func (s *AgentService) SelfStatus(ctx context.Context, node *model.Node) (*AgentSelfStatus, error) {
	if node == nil {
		return nil, apperror.Unauthorized("NODE_INVALID_TOKEN", "节点不存在", nil)
	}
	return &AgentSelfStatus{
		ID:       node.ID,
		Name:     node.Name,
		Status:   node.Status,
		LastSeen: node.LastSeen,
	}, nil
}
