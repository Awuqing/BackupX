package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/metrics"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	backupcrypto "backupx/server/pkg/crypto"
)

// RestoreService 管理恢复记录生命周期并在集群中路由执行。
//
// 执行模型：
//   - record.NodeID == 0 或本机节点：Master 本地异步执行（runner.Restore），日志通过 LogHub 推到前端
//   - record.NodeID 指向远程节点：入队 AgentCommand("restore_record")，Agent 拉取 spec 后本地执行
//     并通过 HTTP 回传日志/状态，Master 再广播到 LogHub
type RestoreService struct {
	restores        repository.RestoreRecordRepository
	records         repository.BackupRecordRepository
	tasks           repository.BackupTaskRepository
	targets         repository.StorageTargetRepository
	nodeRepo        repository.NodeRepository
	storageRegistry *storage.Registry
	runnerRegistry  *backup.Registry
	logHub          *backup.LogHub
	cipher          *codec.ConfigCipher
	dispatcher      AgentDispatcher
	eventDispatcher EventDispatcher
	tempDir         string
	semaphore       chan struct{}
	async           func(func(context.Context)) bool
	now             func() time.Time
	metrics         *metrics.Metrics
}

// SetMetrics 注入 Prometheus 采集器。
func (s *RestoreService) SetMetrics(m *metrics.Metrics) {
	s.metrics = m
}

// SetBackgroundRunner binds local restore work to the application lifecycle.
func (s *RestoreService) SetBackgroundRunner(runner BackgroundRunner) {
	if runner != nil {
		s.async = runner.Go
	}
}

// NewRestoreService 构造恢复服务。maxConcurrent 控制本地并发恢复数。
func NewRestoreService(
	restores repository.RestoreRecordRepository,
	records repository.BackupRecordRepository,
	tasks repository.BackupTaskRepository,
	targets repository.StorageTargetRepository,
	nodeRepo repository.NodeRepository,
	storageRegistry *storage.Registry,
	runnerRegistry *backup.Registry,
	logHub *backup.LogHub,
	cipher *codec.ConfigCipher,
	dispatcher AgentDispatcher,
	tempDir string,
	maxConcurrent int,
) *RestoreService {
	if tempDir == "" {
		tempDir = "/tmp/backupx-restore"
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	return &RestoreService{
		restores:        restores,
		records:         records,
		tasks:           tasks,
		targets:         targets,
		nodeRepo:        nodeRepo,
		storageRegistry: storageRegistry,
		runnerRegistry:  runnerRegistry,
		logHub:          logHub,
		cipher:          cipher,
		dispatcher:      dispatcher,
		tempDir:         tempDir,
		semaphore:       make(chan struct{}, maxConcurrent),
		async:           runDetached,
		now:             func() time.Time { return time.Now().UTC() },
	}
}

// SetEventDispatcher 注入事件分发通道，用于恢复完成/失败的 Webhook 派发。
func (s *RestoreService) SetEventDispatcher(dispatcher EventDispatcher) {
	s.eventDispatcher = dispatcher
}

// RestoreRecordSummary 列表项。
type RestoreRecordSummary struct {
	RestoreTime     *time.Time `json:"restoreTime,omitempty"`
	ID              uint       `json:"id"`
	BackupRecordID  uint       `json:"backupRecordId"`
	TaskID          uint       `json:"taskId"`
	TaskName        string     `json:"taskName"`
	NodeID          uint       `json:"nodeId"`
	NodeName        string     `json:"nodeName,omitempty"`
	Status          string     `json:"status"`
	ErrorMessage    string     `json:"errorMessage"`
	DurationSeconds int        `json:"durationSeconds"`
	StartedAt       time.Time  `json:"startedAt"`
	CompletedAt     *time.Time `json:"completedAt,omitempty"`
	TriggeredBy     string     `json:"triggeredBy"`
	BackupFileName  string     `json:"backupFileName,omitempty"`
}

// RestoreRecordDetail 详情（含日志）。
type RestoreRecordDetail struct {
	RestoreRecordSummary
	TargetPath string            `json:"targetPath,omitempty"`
	LogContent string            `json:"logContent"`
	LogEvents  []backup.LogEvent `json:"logEvents,omitempty"`
}

// Start 触发一次恢复。返回新建 RestoreRecord 详情。
// 若任务绑定远程节点：入队 AgentCommand 后立即返回（状态为 running）
// 若本地：异步执行并立即返回。
func (s *RestoreService) Start(ctx context.Context, backupRecordID uint, triggeredBy string) (*RestoreRecordDetail, error) {
	return s.StartSelective(ctx, backupRecordID, nil, "", triggeredBy)
}

// StartSelective 启动恢复。两个可选项均仅适用于本机文件备份：
//   - selectedPaths 非空时仅恢复选中的文件/目录（及其子项），用于按需（选择性）恢复；
//   - targetPath 非空时把归档恢复到该绝对目录而非原始源路径父目录（迁移/测试/并排恢复）。
func (s *RestoreService) StartSelective(ctx context.Context, backupRecordID uint, selectedPaths []string, targetPath string, triggeredBy string, restoreTimes ...string) (*RestoreRecordDetail, error) {
	record, err := s.records.FindByID(ctx, backupRecordID)
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_GET_FAILED", "无法获取备份记录", err)
	}
	if record == nil {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", fmt.Errorf("backup record %d not found", backupRecordID))
	}
	if record.Status != model.BackupRecordStatusSuccess {
		return nil, apperror.BadRequest("RESTORE_SOURCE_INVALID", "只能恢复状态为成功的备份记录", nil)
	}
	task, err := s.tasks.FindByID(ctx, record.TaskID)
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_GET_FAILED", "无法获取关联备份任务", err)
	}
	if task == nil {
		return nil, apperror.New(404, "BACKUP_TASK_NOT_FOUND", "关联的备份任务不存在", fmt.Errorf("backup task %d not found", record.TaskID))
	}
	// 0 也有明确含义（Master）。任务迁移或改用节点池后，历史备份仍归原执行节点。
	restoreNodeID := record.NodeID
	remoteNode, err := resolveRemoteExecutionNode(ctx, s.nodeRepo, restoreNodeID)
	if err != nil {
		return nil, err
	}
	if len(selectedPaths) > 0 {
		if task.Type != model.BackupTaskTypeFile {
			return nil, apperror.BadRequest("RESTORE_SELECTIVE_UNSUPPORTED", "按需（选择性）恢复仅支持文件类型备份", nil)
		}
		if remoteNode != nil {
			return nil, apperror.BadRequest("RESTORE_SELECTIVE_REMOTE_UNSUPPORTED", "按需恢复当前仅支持本机 Master 执行", nil)
		}
	}

	startedAt := s.now()

	// 恢复到指定目录：仅文件类型 + 本机执行支持；需为绝对路径。
	targetPath = strings.TrimSpace(targetPath)
	if targetPath != "" {
		if task.Type != model.BackupTaskTypeFile {
			return nil, apperror.BadRequest("RESTORE_TARGET_UNSUPPORTED", "仅文件类型备份支持恢复到指定目录", nil)
		}
		if !filepath.IsAbs(targetPath) {
			return nil, apperror.BadRequest("RESTORE_TARGET_INVALID", "恢复目录必须是绝对路径", nil)
		}
		if remoteNode != nil {
			return nil, apperror.BadRequest("RESTORE_TARGET_REMOTE_UNSUPPORTED", "远程节点恢复暂不支持指定目录，请在该节点本地操作", nil)
		}
	}

	var restoreTime *time.Time
	if len(restoreTimes) > 0 && strings.TrimSpace(restoreTimes[0]) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(restoreTimes[0]))
		if err != nil {
			return nil, apperror.BadRequest("MYSQL_PITR_TIME_INVALID", "恢复时间须为带时区的 RFC3339 格式", err)
		}
		parsed = parsed.UTC().Truncate(time.Second)
		var checkpoint backup.MySQLCheckpoint
		if task.Type != model.BackupTaskTypeMySQL || record.BackupKind != model.BackupKindBinlog || json.Unmarshal([]byte(record.MySQLCheckpoint), &checkpoint) != nil {
			return nil, apperror.BadRequest("MYSQL_PITR_TIME_INVALID", "指定时间点恢复需要选择 MySQL binlog 备份", nil)
		}
		if err := checkpoint.Validate(); err != nil {
			return nil, err
		}
		if parsed.Before(checkpoint.BaselineAt) || !parsed.Before(checkpoint.CapturedAt) {
			return nil, apperror.BadRequest("MYSQL_PITR_TIME_INVALID", "恢复时间须处于全量基线完成至本次日志归档截止之间（不含截止秒）", nil)
		}
		parsed = parsed.UTC()
		restoreTime = &parsed
	}
	chain, err := s.buildRestoreChain(ctx, record)
	if err != nil {
		return nil, apperror.BadRequest("RESTORE_CHAIN_INVALID", err.Error(), err)
	}
	if len(selectedPaths) > 0 {
		if err := validateRestoreSelection(chain, selectedPaths); err != nil {
			return nil, err
		}
	}
	restore := &model.RestoreRecord{
		BackupRecordID: backupRecordID,
		RestoreTime:    restoreTime,
		TaskID:         record.TaskID,
		NodeID:         restoreNodeID,
		TargetPath:     targetPath,
		Status:         model.RestoreRecordStatusRunning,
		StartedAt:      startedAt,
		TriggeredBy:    strings.TrimSpace(triggeredBy),
	}
	if err := s.restores.Create(ctx, restore); err != nil {
		return nil, apperror.Internal("RESTORE_RECORD_CREATE_FAILED", "无法创建恢复记录", err)
	}

	// 远程节点路由
	if remoteNode != nil {
		if s.dispatcher == nil {
			message := "Agent 下发通道未就绪"
			if finalizeErr := s.finalize(ctx, restore.ID, model.RestoreRecordStatusFailed, message); finalizeErr != nil {
				return nil, apperror.Internal("RESTORE_FINALIZE_FAILED", "无法写回恢复失败状态", finalizeErr)
			}
			return nil, apperror.Internal("RESTORE_DISPATCH_UNAVAILABLE", "Agent 下发通道未就绪", nil)
		}
		// 节点离线 → 立即标记 failed，避免记录永远卡在 running
		if remoteNode.Status != model.NodeStatusOnline {
			offlineMsg := fmt.Sprintf("节点 %s 当前离线，无法执行恢复", remoteNode.Name)
			if finalizeErr := s.finalize(ctx, restore.ID, model.RestoreRecordStatusFailed, offlineMsg); finalizeErr != nil {
				return nil, apperror.Internal("RESTORE_FINALIZE_FAILED", "无法写回恢复失败状态", finalizeErr)
			}
			s.logHub.Append(restore.ID, "error", offlineMsg)
			s.logHub.Complete(restore.ID, model.RestoreRecordStatusFailed)
			return nil, apperror.BadRequest("NODE_OFFLINE", offlineMsg, nil)
		}
		if _, dispatchErr := s.dispatcher.EnqueueCommand(ctx, restoreNodeID, model.AgentCommandTypeRestoreRecord, map[string]any{
			"restoreRecordId": restore.ID,
		}); dispatchErr != nil {
			if finalizeErr := s.finalize(ctx, restore.ID, model.RestoreRecordStatusFailed,
				"下发恢复任务到远程节点失败: "+dispatchErr.Error()); finalizeErr != nil {
				dispatchErr = errors.Join(dispatchErr, finalizeErr)
			}
			return nil, apperror.Internal("AGENT_COMMAND_ENQUEUE_FAILED", "无法下发恢复任务到远程节点", dispatchErr)
		}
		s.logHub.Append(restore.ID, "info", fmt.Sprintf("已下发恢复任务到节点 %s（#%d），等待 Agent 执行", remoteNode.Name, restoreNodeID))
		return s.getDetail(ctx, restore.ID)
	}

	// 本地节点：异步执行
	run := func(runCtx context.Context) {
		s.executeLocally(runCtx, restore.ID, task, record, selectedPaths, targetPath, restoreTime)
	}
	if !s.async(run) {
		message := "服务正在关闭，恢复任务未启动"
		if finalizeErr := s.finalize(ctx, restore.ID, model.RestoreRecordStatusFailed, message); finalizeErr != nil {
			return nil, apperror.Internal("RESTORE_FINALIZE_FAILED", "无法写回恢复失败状态", finalizeErr)
		}
		return nil, backgroundTaskUnavailable("RESTORE_SERVICE_SHUTTING_DOWN")
	}
	return s.getDetail(ctx, restore.ID)
}

// 只在有精确清单时校验成员关系。旧差异记录的基线无法列出备份后新增的路径。
func validateRestoreSelection(chain []model.BackupRecord, selected []string) error {
	pending := make(map[string]struct{}, len(selected))
	for _, name := range selected {
		if name == "." || !fs.ValidPath(name) || strings.ContainsRune(name, 0) {
			return apperror.BadRequest("RESTORE_PATH_INVALID", "请选择清单中的归档相对路径", nil)
		}
		pending[name] = struct{}{}
	}
	if strings.TrimSpace(chain[0].Manifest) == "" || (len(chain) > 1 && strings.TrimSpace(chain[1].Manifest) == "") {
		return nil
	}
	manifest, _, err := contentManifest(chain)
	if err != nil {
		return err
	}
	for _, entry := range manifest.Entries {
		// 文件源根目录可能没有独立条目，也允许选择清单中的父目录。
		for name := entry.Path; name != ""; {
			delete(pending, name)
			idx := strings.LastIndexByte(name, '/')
			if idx < 0 {
				break
			}
			name = name[:idx]
		}
		if len(pending) == 0 {
			return nil
		}
	}
	return apperror.BadRequest("RESTORE_PATH_NOT_FOUND", "部分路径不在本次备份中，请刷新清单后重试", nil)
}

// executeLocally 在 Master 本地执行恢复。
func (s *RestoreService) executeLocally(ctx context.Context, restoreID uint, task *model.BackupTask, backupRecord *model.BackupRecord, selectedPaths []string, targetPath string, restoreTimes ...*time.Time) {
	logger := backup.NewExecutionLogger(restoreID, s.logHub)
	status := model.RestoreRecordStatusFailed
	errMessage := ""

	defer func() {
		persistCtx, cancel := finalizationContext(ctx)
		defer cancel()
		finalizeErr := s.finalizeWithLog(persistCtx, restoreID, status, errMessage, logger.String())
		if finalizeErr != nil {
			logger.Errorf("写回恢复记录失败：%v", finalizeErr)
		}
		defer s.logHub.Complete(restoreID, status)
		if dispatchErr := s.dispatchRestoreEvent(persistCtx, restoreID, status, errMessage, task); dispatchErr != nil {
			logger.Warnf("派发恢复结果事件失败：%v", dispatchErr)
		}
	}()

	if !acquireBackgroundSlot(ctx, s.semaphore) {
		errMessage = ctx.Err().Error()
		logger.Warnf("等待恢复执行槽时任务被取消：%v", ctx.Err())
		return
	}
	defer func() { <-s.semaphore }()

	logger.Infof("开始在本地执行恢复（备份记录 #%d）", backupRecord.ID)

	spec, specErr := s.buildTaskSpec(task, backupRecord.StartedAt)
	if specErr != nil {
		errMessage = specErr.Error()
		logger.Errorf("构建恢复规格失败：%v", specErr)
		return
	}
	if len(selectedPaths) > 0 {
		spec.SelectedPaths = selectedPaths
		logger.Infof("按需恢复：仅恢复选中的 %d 个路径", len(selectedPaths))
	}
	// 恢复到指定目录（已在 StartSelective 校验为文件类型+绝对路径+本机）；
	// 应用于恢复链中的每个归档（全量铺底与差异覆盖均落到该目录）。
	if targetPath != "" {
		spec.RestoreTargetPath = targetPath
		logger.Infof("恢复到指定目录：%s", targetPath)
	}
	runner, runnerErr := s.runnerRegistry.Runner(spec.Type)
	if runnerErr != nil {
		errMessage = runnerErr.Error()
		logger.Errorf("不支持的备份类型：%v", runnerErr)
		return
	}

	if err := os.MkdirAll(s.tempDir, 0o755); err != nil {
		errMessage = err.Error()
		logger.Errorf("创建恢复临时父目录失败：%v", err)
		return
	}
	tempDir, tempErr := os.MkdirTemp(s.tempDir, "restore-*")
	if tempErr != nil {
		errMessage = tempErr.Error()
		logger.Errorf("创建恢复临时目录失败：%v", tempErr)
		return
	}
	defer os.RemoveAll(tempDir)

	if len(restoreTimes) > 0 && restoreTimes[0] != nil {
		spec.RestoreTime = *restoreTimes[0]
	}
	// 恢复链：全量 → [自身]；差异 → [基线全量, 自身]，按序应用（全量铺底，差异覆盖并删除）。
	chain, chainErr := s.buildRestoreChain(ctx, backupRecord)
	if chainErr != nil {
		errMessage = chainErr.Error()
		logger.Errorf("%v", chainErr)
		return
	}
	if mysqlRunner, ok := runner.(*backup.MySQLRunner); ok {
		paths := make([]string, 0, len(chain))
		for i := range chain {
			artifact, err := s.downloadRestoreArtifact(ctx, &chain[i], tempDir, logger)
			if err == nil {
				artifact, err = mysqlRunner.PrepareRestore(ctx, spec, artifact, logger)
			}
			if err != nil {
				errMessage = err.Error()
				logger.Errorf("MySQL 恢复预检失败：%v", err)
				return
			}
			paths = append(paths, artifact)
		}
		for _, artifact := range paths {
			if err := runner.Restore(ctx, spec, artifact, logger); err != nil {
				errMessage = err.Error()
				logger.Errorf("MySQL 恢复失败：%v", err)
				return
			}
		}
		status = model.RestoreRecordStatusSuccess
		logger.Infof("MySQL 恢复执行成功")
		return
	}
	logger.Infof("开始执行 %s 恢复（恢复链含 %d 个备份）", spec.Type, len(chain))
	for idx := range chain {
		rec := chain[idx]
		if len(chain) > 1 {
			logger.Infof("恢复链 [%d/%d]：应用备份记录 #%d（%s）", idx+1, len(chain), rec.ID, backupKindLabel(rec.BackupKind))
		}
		if err := s.restoreArtifact(ctx, &rec, spec, runner, tempDir, logger); err != nil {
			errMessage = err.Error()
			logger.Errorf("恢复执行失败：%v", err)
			return
		}
	}
	status = model.RestoreRecordStatusSuccess
	logger.Infof("恢复执行成功")
}

// restoreArtifact 下载、完整性校验、解密解压并通过 runner 应用单个备份记录的归档。
// 每个记录使用独立子目录，避免恢复链中基线/差异的同名归档相互覆盖。
func (s *RestoreService) restoreArtifact(ctx context.Context, record *model.BackupRecord, spec backup.TaskSpec, runner backup.BackupRunner, parentTempDir string, logger *backup.ExecutionLogger) error {
	if record.BackupKind == model.BackupKindRepository {
		provider, err := s.resolveProvider(ctx, record.StorageTargetID)
		if err != nil {
			return err
		}
		logger.Infof("读取 CDC 仓库快照：%s", record.StoragePath)
		return backup.NewRepositoryStore(s.cipher.Key()).Restore(ctx, provider, record.StoragePath, record.Checksum, spec, logger)
	}
	preparedPath, err := s.downloadRestoreArtifact(ctx, record, parentTempDir, logger)
	if err != nil {
		return err
	}
	return runner.Restore(ctx, spec, preparedPath, logger)
}

func (s *RestoreService) buildRestoreChain(ctx context.Context, record *model.BackupRecord) ([]model.BackupRecord, error) {
	return loadBackupChain(ctx, s.records, record)
}

// loadBackupChain 返回恢复某记录所需、按应用顺序排列的记录链：
// 全量 → [自身]；差异 → [基线全量, 自身]。基线缺失/不可用时报错，杜绝残缺恢复。
func loadBackupChain(ctx context.Context, records repository.BackupRecordRepository, record *model.BackupRecord) ([]model.BackupRecord, error) {
	if record.BackupKind == model.BackupKindBinlog && record.BaseRecordID == 0 {
		return nil, fmt.Errorf("MySQL 日志归档缺少全量基线")
	}
	if record.BackupKind != model.BackupKindDifferential && record.BackupKind != model.BackupKindBinlog {
		return []model.BackupRecord{*record}, nil
	}
	if record.BaseRecordID == 0 {
		return nil, fmt.Errorf("差异备份缺少全量基线")
	}
	base, err := records.FindByID(ctx, record.BaseRecordID)
	if err != nil {
		return nil, fmt.Errorf("读取基线全量 #%d 失败: %w", record.BaseRecordID, err)
	}
	if base == nil {
		return nil, fmt.Errorf("基线全量 #%d 不存在，无法恢复", record.BaseRecordID)
	}
	if base.Status != model.BackupRecordStatusSuccess || strings.TrimSpace(base.StoragePath) == "" || base.TaskID != record.TaskID || base.NodeID != record.NodeID || base.BackupKind != model.BackupKindFull {
		return nil, fmt.Errorf("基线全量 #%d 不可用，无法恢复", record.BaseRecordID)
	}
	if record.BackupKind == model.BackupKindBinlog {
		var full, logs backup.MySQLCheckpoint
		if json.Unmarshal([]byte(base.MySQLCheckpoint), &full) != nil || json.Unmarshal([]byte(record.MySQLCheckpoint), &logs) != nil || full.Validate() != nil || logs.Validate() != nil || !full.Full || logs.Full || full.ServerUUID != logs.ServerUUID || full.Source != logs.Source || full.StartFile != logs.StartFile || full.StartPosition != logs.StartPosition || !full.BaselineAt.Equal(logs.BaselineAt) {
			return nil, fmt.Errorf("MySQL 全量基线与日志归档不匹配，无法恢复")
		}
	}
	return []model.BackupRecord{*base, *record}, nil
}

func backupKindLabel(kind string) string {
	if kind == model.BackupKindRepository {
		return "CDC 仓库快照"
	}
	if kind == model.BackupKindBinlog {
		return "MySQL binlog"
	}
	if kind == model.BackupKindDifferential {
		return "差异"
	}
	return "全量"
}

// dispatchRestoreEvent 按终态向事件总线派发 restore_success 或 restore_failed。
// eventDispatcher 未注入时静默忽略，保持向后兼容。
func (s *RestoreService) dispatchRestoreEvent(ctx context.Context, restoreID uint, status, errMessage string, task *model.BackupTask) error {
	if s.eventDispatcher == nil {
		return nil
	}
	var eventType, title string
	switch status {
	case model.RestoreRecordStatusSuccess:
		eventType = model.NotificationEventRestoreSuccess
		title = "BackupX 恢复成功"
	case model.RestoreRecordStatusFailed:
		eventType = model.NotificationEventRestoreFailed
		title = "BackupX 恢复失败"
	default:
		return nil
	}
	taskName := "未知任务"
	if task != nil {
		taskName = task.Name
	}
	body := fmt.Sprintf("任务：%s\n恢复记录：#%d\n状态：%s", taskName, restoreID, status)
	if errMessage != "" {
		body += "\n错误：" + errMessage
	}
	fields := map[string]any{
		"restoreId": restoreID,
		"taskName":  taskName,
		"status":    status,
		"error":     errMessage,
	}
	if task != nil {
		fields["taskId"] = task.ID
	}
	return s.eventDispatcher.DispatchEvent(ctx, eventType, title, body, fields)
}

// resolveProvider 解密存储目标配置并创建 provider（共享实现）。
func (s *RestoreService) resolveProvider(ctx context.Context, targetID uint) (storage.StorageProvider, error) {
	return resolveStorageProvider(ctx, s.targets, s.storageRegistry, s.cipher, targetID)
}

// prepareArtifact 根据文件后缀依次解密、解压（共享实现）。
func (s *RestoreService) prepareArtifact(artifactPath string, logger *backup.ExecutionLogger) (string, error) {
	return prepareBackupArtifact(s.cipher, artifactPath, logger)
}

// buildTaskSpec 由任务构建执行规格（共享实现）。
func (s *RestoreService) buildTaskSpec(task *model.BackupTask, startedAt time.Time) (backup.TaskSpec, error) {
	return buildBackupTaskSpec(s.cipher, task, startedAt, s.tempDir)
}

// finalize 只更新状态和错误信息，不写 log（用于失败的 dispatch 路径）。
func (s *RestoreService) finalize(ctx context.Context, restoreID uint, status, errMessage string) error {
	return s.finalizeWithLog(ctx, restoreID, status, errMessage, "")
}

// finalizeWithLog 把恢复记录写成终态。
func (s *RestoreService) finalizeWithLog(ctx context.Context, restoreID uint, status, errMessage, logContent string) error {
	record, err := s.restores.FindByID(ctx, restoreID)
	if err != nil {
		return err
	}
	if record == nil {
		return fmt.Errorf("restore record %d not found", restoreID)
	}
	completedAt := s.now()
	record.Status = status
	record.ErrorMessage = strings.TrimSpace(errMessage)
	if strings.TrimSpace(logContent) != "" {
		record.LogContent = strings.TrimSpace(logContent)
	}
	record.DurationSeconds = int(completedAt.Sub(record.StartedAt).Seconds())
	record.CompletedAt = &completedAt
	s.metrics.ObserveRestore(status)
	return s.restores.Update(ctx, record)
}

// Get 查恢复记录详情。
func (s *RestoreService) Get(ctx context.Context, restoreID uint) (*RestoreRecordDetail, error) {
	return s.getDetail(ctx, restoreID)
}

// List 列表。
func (s *RestoreService) Page(ctx context.Context, input RestoreRecordListInput, page, size int) (*RecordPage[RestoreRecordSummary], error) {
	input.Status = strings.TrimSpace(input.Status)
	return loadRecordPage(input.Status, page, size, func() (map[string]int64, error) {
		scope := repository.RestoreRecordListOptions(input)
		scope.Status = ""
		return s.restores.CountByStatus(ctx, scope)
	}, func(limit, offset int) ([]RestoreRecordSummary, error) {
		input.Limit, input.Offset = limit, offset
		return s.List(ctx, input)
	})
}

func (s *RestoreService) List(ctx context.Context, input RestoreRecordListInput) ([]RestoreRecordSummary, error) {
	input.Status = strings.TrimSpace(input.Status)
	items, err := s.restores.List(ctx, repository.RestoreRecordListOptions(input))
	if err != nil {
		return nil, apperror.Internal("RESTORE_RECORD_LIST_FAILED", "无法获取恢复记录列表", err)
	}
	result := make([]RestoreRecordSummary, 0, len(items))
	nodeNames := map[uint]string{}
	for _, item := range items {
		nodeName := ""
		if item.NodeID > 0 && s.nodeRepo != nil {
			if cached, ok := nodeNames[item.NodeID]; ok {
				nodeName = cached
			} else if node, err := s.nodeRepo.FindByID(ctx, item.NodeID); err == nil && node != nil {
				nodeName = node.Name
				nodeNames[item.NodeID] = node.Name
			}
		}
		result = append(result, toRestoreRecordSummary(&item, nodeName))
	}
	return result, nil
}

// SubscribeLogs 订阅指定恢复记录的实时日志。
func (s *RestoreService) SubscribeLogs(ctx context.Context, restoreID uint, buffer int) (<-chan backup.LogEvent, func(), error) {
	return subscribeRecordLogs(s.logHub, restoreID, buffer, func() (string, error) {
		record, err := s.restores.FindByID(ctx, restoreID)
		if err != nil {
			return "", apperror.Internal("RESTORE_RECORD_GET_FAILED", "无法获取恢复记录详情", err)
		}
		if record == nil {
			return "", apperror.New(404, "RESTORE_RECORD_NOT_FOUND", "恢复记录不存在", nil)
		}
		return record.Status, nil
	})
}

// RestoreRecordListInput 列表查询参数。
type RestoreRecordListInput repository.RestoreRecordListOptions

// --- Agent 侧调用接口 ---

// AgentRestoreSpec 下发给 Agent 执行恢复的完整规格。
type AgentRestoreArtifact struct {
	BackupRecordID uint                     `json:"backupRecordId"`
	FileName       string                   `json:"fileName"`
	StoragePath    string                   `json:"storagePath"`
	Checksum       string                   `json:"checksum"`
	EncryptionKey  string                   `json:"encryptionKey,omitempty"`
	Storage        AgentStorageTargetConfig `json:"storage"`
}

type AgentRestoreSpec struct {
	RestoreTime     *time.Time               `json:"restoreTime,omitempty"`
	Artifacts       []AgentRestoreArtifact   `json:"artifacts,omitempty"`
	RestoreRecordID uint                     `json:"restoreRecordId"`
	BackupRecordID  uint                     `json:"backupRecordId"`
	TaskID          uint                     `json:"taskId"`
	TaskName        string                   `json:"taskName"`
	Type            string                   `json:"type"`
	SourcePath      string                   `json:"sourcePath,omitempty"`
	SourcePaths     []string                 `json:"sourcePaths,omitempty"`
	DBHost          string                   `json:"dbHost,omitempty"`
	DBPort          int                      `json:"dbPort,omitempty"`
	DBUser          string                   `json:"dbUser,omitempty"`
	DBPassword      string                   `json:"dbPassword,omitempty"`
	DBName          string                   `json:"dbName,omitempty"`
	DBPath          string                   `json:"dbPath,omitempty"`
	ExtraConfig     string                   `json:"extraConfig,omitempty"`
	Compression     string                   `json:"compression"`
	EncryptionKey   string                   `json:"encryptionKey,omitempty"`
	Encrypt         bool                     `json:"encrypt"`
	Storage         AgentStorageTargetConfig `json:"storage"`
	StoragePath     string                   `json:"storagePath"`
	FileName        string                   `json:"fileName"`
	// Checksum 源备份对象的 SHA-256（小写 hex）；Agent 在还原前据此校验完整性。
	Checksum string `json:"checksum,omitempty"`
}

// AgentRestoreUpdate Agent 回传的增量更新。
type AgentRestoreUpdate struct {
	Status       string `json:"status,omitempty"`
	ErrorMessage string `json:"errorMessage,omitempty"`
	LogAppend    string `json:"logAppend,omitempty"`
}

// GetAgentRestoreSpec 供 Agent 拉取恢复规格。需校验恢复记录属于当前节点。
func (s *RestoreService) GetAgentRestoreSpec(ctx context.Context, node *model.Node, restoreID uint) (*AgentRestoreSpec, error) {
	restore, err := s.restores.FindByID(ctx, restoreID)
	if err != nil {
		return nil, err
	}
	if restore == nil {
		return nil, apperror.New(404, "RESTORE_RECORD_NOT_FOUND", "恢复记录不存在", nil)
	}
	if node == nil || restore.NodeID != node.ID || restore.Status != model.RestoreRecordStatusRunning {
		return nil, apperror.Unauthorized("RESTORE_RECORD_FORBIDDEN", "恢复记录不属于当前节点", nil)
	}
	backupRecord, err := s.records.FindByID(ctx, restore.BackupRecordID)
	if err != nil {
		return nil, err
	}
	if backupRecord == nil {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "源备份记录不存在", nil)
	}
	task, err := s.tasks.FindByID(ctx, restore.TaskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, apperror.New(404, "BACKUP_TASK_NOT_FOUND", "备份任务不存在", nil)
	}
	// 解密数据库密码
	dbPassword := ""
	if strings.TrimSpace(task.DBPasswordCiphertext) != "" {
		plain, decErr := s.cipher.Decrypt(task.DBPasswordCiphertext)
		if decErr != nil {
			return nil, fmt.Errorf("decrypt db password: %w", decErr)
		}
		dbPassword = string(plain)
	}
	// 拆开 sourcePaths
	sourcePaths := []string{}
	if strings.TrimSpace(task.SourcePaths) != "" {
		_ = json.Unmarshal([]byte(task.SourcePaths), &sourcePaths)
	}
	chain, err := s.buildRestoreChain(ctx, backupRecord)
	if err != nil {
		return nil, err
	}
	artifacts := make([]AgentRestoreArtifact, 0, len(chain))
	for _, rec := range chain {
		itemTarget, err := s.targets.FindByID(ctx, rec.StorageTargetID)
		if err != nil {
			return nil, err
		}
		if itemTarget == nil {
			return nil, apperror.BadRequest("BACKUP_STORAGE_TARGET_INVALID", "恢复链存储目标不存在", nil)
		}
		mode := storage.TransferModeDirect
		var cfg []byte
		if rec.StorageTransferMode == storage.TransferModeMasterRelay {
			mode = storage.TransferModeMasterRelay
		} else {
			cfg, err = s.cipher.Decrypt(itemTarget.ConfigCiphertext)
			if err != nil {
				return nil, err
			}
			cfg, err = storage.ConfigForAgent(cfg)
			if err != nil {
				return nil, err
			}
		}
		artifacts = append(artifacts, AgentRestoreArtifact{BackupRecordID: rec.ID, FileName: rec.FileName, StoragePath: rec.StoragePath, Checksum: rec.Checksum, EncryptionKey: hex.EncodeToString(backupcrypto.RecordKey(s.cipher.Key(), rec.ID)), Storage: AgentStorageTargetConfig{ID: itemTarget.ID, Type: itemTarget.Type, Name: itemTarget.Name, Config: json.RawMessage(cfg), TransferMode: mode}})
	}
	return &AgentRestoreSpec{
		RestoreTime: restore.RestoreTime, Artifacts: artifacts,
		RestoreRecordID: restore.ID,
		BackupRecordID:  backupRecord.ID,
		TaskID:          task.ID,
		TaskName:        task.Name,
		Type:            task.Type,
		SourcePath:      task.SourcePath,
		SourcePaths:     sourcePaths,
		DBHost:          task.DBHost,
		DBPort:          task.DBPort,
		DBUser:          task.DBUser,
		DBPassword:      dbPassword,
		DBName:          task.DBName,
		DBPath:          task.DBPath,
		ExtraConfig:     task.ExtraConfig,
		Compression:     task.Compression,
		Encrypt:         strings.HasSuffix(strings.ToLower(backupRecord.FileName), ".enc"),
		EncryptionKey:   hex.EncodeToString(backupcrypto.RecordKey(s.cipher.Key(), backupRecord.ID)),
		Storage:         artifacts[len(artifacts)-1].Storage,
		StoragePath:     backupRecord.StoragePath,
		FileName:        backupRecord.FileName,
		Checksum:        backupRecord.Checksum,
	}, nil
}

type AgentArtifactDownload struct {
	Reader io.ReadCloser
	Size   int64
}

// DownloadAgentArtifact opens a Master-local object for authenticated streaming
// back to the Agent that owns the restore record.
func (s *RestoreService) DownloadAgentArtifact(ctx context.Context, node *model.Node, restoreID uint, recordIDs ...uint) (*AgentArtifactDownload, error) {
	if node == nil {
		return nil, apperror.Unauthorized("RESTORE_RECORD_FORBIDDEN", "恢复记录不属于当前节点", nil)
	}
	restore, err := s.restores.FindByID(ctx, restoreID)
	if err != nil {
		return nil, err
	}
	if restore == nil {
		return nil, apperror.New(404, "RESTORE_RECORD_NOT_FOUND", "恢复记录不存在", nil)
	}
	if restore.NodeID != node.ID {
		return nil, apperror.Unauthorized("RESTORE_RECORD_FORBIDDEN", "恢复记录不属于当前节点", nil)
	}
	if isRestoreRecordTerminal(restore.Status) {
		return nil, apperror.BadRequest("RESTORE_RECORD_TERMINAL", "恢复记录已结束，不能继续下载产物", nil)
	}
	record, err := s.records.FindByID(ctx, restore.BackupRecordID)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "源备份记录不存在", nil)
	}
	if len(recordIDs) > 0 && recordIDs[0] != record.ID {
		chain, err := s.buildRestoreChain(ctx, record)
		if err != nil {
			return nil, err
		}
		var selected *model.BackupRecord
		for i := range chain {
			if chain[i].ID == recordIDs[0] {
				selected = &chain[i]
				break
			}
		}
		if selected == nil {
			return nil, apperror.Unauthorized("RESTORE_RECORD_FORBIDDEN", "对象不在本次恢复链中", nil)
		}
		record = selected
	}
	target, err := s.targets.FindByID(ctx, record.StorageTargetID)
	if err != nil {
		return nil, err
	}
	if target == nil || !strings.EqualFold(target.Type, storage.TypeLocalDisk) || record.StorageTransferMode != storage.TransferModeMasterRelay {
		return nil, apperror.BadRequest("AGENT_ARTIFACT_RELAY_UNSUPPORTED", "该存储目标应由 Agent 直接下载", nil)
	}
	configMap := map[string]any{}
	if err := s.cipher.DecryptJSON(target.ConfigCiphertext, &configMap); err != nil {
		return nil, fmt.Errorf("decrypt storage config: %w", err)
	}
	provider, err := s.storageRegistry.Create(ctx, target.Type, configMap)
	if err != nil {
		return nil, fmt.Errorf("create master relay provider: %w", err)
	}
	reader, err := provider.Download(ctx, record.StoragePath)
	if err != nil {
		return nil, fmt.Errorf("open master relay artifact: %w", err)
	}
	size := record.FileSize
	if size <= 0 {
		size = -1
	}
	return &AgentArtifactDownload{Reader: reader, Size: size}, nil
}

// UpdateAgentRestore Agent 回传状态/日志。
func (s *RestoreService) UpdateAgentRestore(ctx context.Context, node *model.Node, restoreID uint, update AgentRestoreUpdate) error {
	restore, err := s.restores.FindByID(ctx, restoreID)
	if err != nil {
		return err
	}
	if restore == nil {
		return apperror.New(404, "RESTORE_RECORD_NOT_FOUND", "恢复记录不存在", nil)
	}
	if restore.NodeID != node.ID {
		return apperror.Unauthorized("RESTORE_RECORD_FORBIDDEN", "恢复记录不属于当前节点", nil)
	}
	if isRestoreRecordTerminal(restore.Status) {
		return nil
	}
	// 追加日志到 LogHub + DB
	if strings.TrimSpace(update.LogAppend) != "" {
		for _, line := range strings.Split(update.LogAppend, "\n") {
			trimmed := strings.TrimRight(line, "\r")
			if strings.TrimSpace(trimmed) == "" {
				continue
			}
			s.logHub.Append(restoreID, "info", trimmed)
		}
		if strings.TrimSpace(restore.LogContent) == "" {
			restore.LogContent = update.LogAppend
		} else {
			if !strings.HasSuffix(restore.LogContent, "\n") {
				restore.LogContent += "\n"
			}
			restore.LogContent += update.LogAppend
		}
	}
	if update.Status != "" {
		restore.Status = update.Status
		if update.Status == model.RestoreRecordStatusSuccess || update.Status == model.RestoreRecordStatusFailed {
			completedAt := s.now()
			restore.CompletedAt = &completedAt
			restore.DurationSeconds = int(completedAt.Sub(restore.StartedAt).Seconds())
			if strings.TrimSpace(update.ErrorMessage) != "" {
				restore.ErrorMessage = strings.TrimSpace(update.ErrorMessage)
			}
		}
	}
	if err := s.restores.Update(ctx, restore); err != nil {
		return err
	}
	if update.Status == model.RestoreRecordStatusSuccess || update.Status == model.RestoreRecordStatusFailed {
		s.logHub.Complete(restoreID, update.Status)
	}
	return nil
}

func isRestoreRecordTerminal(status string) bool {
	return status == model.RestoreRecordStatusSuccess || status == model.RestoreRecordStatusFailed
}

// --- 内部辅助 ---

func (s *RestoreService) getDetail(ctx context.Context, restoreID uint) (*RestoreRecordDetail, error) {
	record, err := s.restores.FindByID(ctx, restoreID)
	if err != nil {
		return nil, apperror.Internal("RESTORE_RECORD_GET_FAILED", "无法获取恢复记录详情", err)
	}
	if record == nil {
		return nil, apperror.New(404, "RESTORE_RECORD_NOT_FOUND", "恢复记录不存在", nil)
	}
	nodeName := ""
	if record.NodeID > 0 && s.nodeRepo != nil {
		if node, err := s.nodeRepo.FindByID(ctx, record.NodeID); err == nil && node != nil {
			nodeName = node.Name
		}
	}
	detail := &RestoreRecordDetail{
		RestoreRecordSummary: toRestoreRecordSummary(record, nodeName),
		TargetPath:           record.TargetPath,
		LogContent:           record.LogContent,
	}
	if record.Status == model.RestoreRecordStatusRunning && s.logHub != nil {
		events := s.logHub.Snapshot(record.ID)
		detail.LogEvents = events
		if len(events) > 0 {
			lines := make([]string, 0, len(events))
			for _, event := range events {
				lines = append(lines, event.Message)
			}
			detail.LogContent = strings.Join(lines, "\n")
		}
	}
	return detail, nil
}

func toRestoreRecordSummary(item *model.RestoreRecord, nodeName string) RestoreRecordSummary {
	summary := RestoreRecordSummary{
		RestoreTime:     item.RestoreTime,
		ID:              item.ID,
		BackupRecordID:  item.BackupRecordID,
		TaskID:          item.TaskID,
		TaskName:        item.Task.Name,
		NodeID:          item.NodeID,
		NodeName:        nodeName,
		Status:          item.Status,
		ErrorMessage:    item.ErrorMessage,
		DurationSeconds: item.DurationSeconds,
		StartedAt:       item.StartedAt,
		CompletedAt:     item.CompletedAt,
		TriggeredBy:     item.TriggeredBy,
	}
	if strings.TrimSpace(item.BackupRecord.FileName) != "" {
		summary.BackupFileName = item.BackupRecord.FileName
	}
	return summary
}

func (s *RestoreService) downloadRestoreArtifact(ctx context.Context, record *model.BackupRecord, parentTempDir string, logger *backup.ExecutionLogger) (string, error) {
	provider, err := s.resolveProvider(ctx, record.StorageTargetID)
	if err != nil {
		return "", err
	}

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
		if err := verifyArtifactChecksum(artifactPath, record.Checksum); err != nil {
			return "", fmt.Errorf("完整性校验失败：%w", err)
		}
	}
	preparedPath, err := s.prepareArtifact(artifactPath, logger)
	if err != nil {
		return "", fmt.Errorf("准备恢复文件失败：%w", err)
	}
	return preparedPath, nil
}
