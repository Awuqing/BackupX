package service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/metrics"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
)

// VerificationService 管理备份验证（恢复演练）记录生命周期。
//
// 执行模型 v1：仅在 Master 本地执行。
//   - 下载备份对象到临时沙箱（local_disk 跨节点场景因 Master 取不到远程文件而失败；
//     返回明确错误告知用户）
//   - 解密 + 解压
//   - 快速模式按类型检查格式，深度模式在隔离目录恢复并核对文件
//   - 不触碰任务源数据
//
// Agent 侧执行（远程节点直接验证本地备份）作为未来扩展点。
type VerificationService struct {
	verifications   repository.VerificationRecordRepository
	records         repository.BackupRecordRepository
	tasks           repository.BackupTaskRepository
	targets         repository.StorageTargetRepository
	nodeRepo        repository.NodeRepository
	storageRegistry *storage.Registry
	logHub          *backup.LogHub
	cipher          *codec.ConfigCipher
	notifier        VerificationNotifier
	events          *EventBroadcaster
	tempDir         string
	semaphore       chan struct{}
	async           func(func(context.Context)) bool
	now             func() time.Time
	metrics         *metrics.Metrics
}

// SetMetrics 注入 Prometheus 采集器。
func (s *VerificationService) SetMetrics(m *metrics.Metrics) {
	s.metrics = m
}

// SetBroadcaster 单独推送验证通过事件，保持外部通知只在失败时发送。
func (s *VerificationService) SetBroadcaster(events *EventBroadcaster) {
	s.events = events
}

// SetBackgroundRunner binds local verification work to the application lifecycle.
func (s *VerificationService) SetBackgroundRunner(runner BackgroundRunner) {
	if runner != nil {
		s.async = runner.Go
	}
}

// VerificationNotifier 给用户推送验证完成/失败通知。
// 可选注入：未注入时仅写记录。
type VerificationNotifier interface {
	NotifyVerificationResult(ctx context.Context, task *model.BackupTask, record *model.VerificationRecord) error
}

type noopVerificationNotifier struct{}

func (noopVerificationNotifier) NotifyVerificationResult(context.Context, *model.BackupTask, *model.VerificationRecord) error {
	return nil
}

// VerificationEventNotifier 适配 NotificationService 的事件分发，面向 verify_failed 事件。
type VerificationEventNotifier struct {
	dispatcher EventDispatcher
}

// EventDispatcher 抽象事件派发（实现者：NotificationService）。
type EventDispatcher interface {
	DispatchEvent(ctx context.Context, eventType, title, body string, fields map[string]any) error
}

// NewVerificationEventNotifier 构造一个事件分发 adapter。dispatcher 为 nil 时退化为 noop。
func NewVerificationEventNotifier(dispatcher EventDispatcher) VerificationNotifier {
	if dispatcher == nil {
		return noopVerificationNotifier{}
	}
	return &VerificationEventNotifier{dispatcher: dispatcher}
}

func (v *VerificationEventNotifier) NotifyVerificationResult(ctx context.Context, task *model.BackupTask, record *model.VerificationRecord) error {
	if record == nil || record.Status != model.VerificationRecordStatusFailed {
		return nil
	}
	taskName := "未知任务"
	if task != nil {
		taskName = task.Name
	}
	title := "BackupX 备份验证失败"
	body := fmt.Sprintf("任务：%s\n验证记录：#%d\n错误：%s", taskName, record.ID, record.ErrorMessage)
	fields := map[string]any{
		"taskId":         record.TaskID,
		"taskName":       taskName,
		"verifyId":       record.ID,
		"backupRecordId": record.BackupRecordID,
		"error":          record.ErrorMessage,
	}
	return v.dispatcher.DispatchEvent(ctx, model.NotificationEventVerifyFailed, title, body, fields)
}

func NewVerificationService(
	verifications repository.VerificationRecordRepository,
	records repository.BackupRecordRepository,
	tasks repository.BackupTaskRepository,
	targets repository.StorageTargetRepository,
	nodeRepo repository.NodeRepository,
	storageRegistry *storage.Registry,
	logHub *backup.LogHub,
	cipher *codec.ConfigCipher,
	tempDir string,
	maxConcurrent int,
) *VerificationService {
	if tempDir == "" {
		tempDir = "/tmp/backupx-verify"
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	return &VerificationService{
		verifications:   verifications,
		records:         records,
		tasks:           tasks,
		targets:         targets,
		nodeRepo:        nodeRepo,
		storageRegistry: storageRegistry,
		logHub:          logHub,
		cipher:          cipher,
		notifier:        noopVerificationNotifier{},
		tempDir:         tempDir,
		semaphore:       make(chan struct{}, maxConcurrent),
		async:           runDetached,
		now:             func() time.Time { return time.Now().UTC() },
	}
}

// SetNotifier 注入通知器。
func (s *VerificationService) SetNotifier(notifier VerificationNotifier) {
	if notifier != nil {
		s.notifier = notifier
	}
}

// VerificationRecordSummary 列表项。
type VerificationRecordSummary struct {
	ID              uint       `json:"id"`
	BackupRecordID  uint       `json:"backupRecordId"`
	TaskID          uint       `json:"taskId"`
	TaskName        string     `json:"taskName"`
	NodeID          uint       `json:"nodeId"`
	Mode            string     `json:"mode"`
	Status          string     `json:"status"`
	Summary         string     `json:"summary"`
	ErrorMessage    string     `json:"errorMessage"`
	DurationSeconds int        `json:"durationSeconds"`
	StartedAt       time.Time  `json:"startedAt"`
	CompletedAt     *time.Time `json:"completedAt,omitempty"`
	TriggeredBy     string     `json:"triggeredBy"`
	BackupFileName  string     `json:"backupFileName,omitempty"`
}

type VerificationRecordDetail struct {
	VerificationRecordSummary
	LogContent string            `json:"logContent"`
	LogEvents  []backup.LogEvent `json:"logEvents,omitempty"`
}

type VerificationRecordListInput repository.VerificationRecordListOptions

// StartByTask 从指定任务的"最新成功备份"触发一次验证。
// 常用于调度器或手动 UI 按钮。
func (s *VerificationService) StartByTask(ctx context.Context, taskID uint, mode, triggeredBy string) (*VerificationRecordDetail, error) {
	recordID, err := s.records.LatestSuccessID(ctx, taskID, s.now())
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_LIST_FAILED", "无法获取备份记录", err)
	}
	if recordID == 0 {
		return nil, apperror.BadRequest("VERIFY_NO_SOURCE", "该任务尚无成功的备份记录可验证", nil)
	}
	return s.Start(ctx, recordID, mode, triggeredBy)
}

func verificationSupported(taskType string, pitr bool) bool {
	return !pitr && taskType != "sqlserver" && taskType != model.BackupTaskTypeMongoDB
}

// validateVerificationMode 供定时策略和手动请求复用，避免将仅检查文件头的结果标为深度验证。
func validateVerificationMode(taskType, mode string, pitr bool) error {
	if !verificationSupported(taskType, pitr) {
		return apperror.BadRequest("VERIFY_TYPE_UNSUPPORTED", "该归档格式暂不支持内置验证，请在隔离实例演练恢复", nil)
	}
	if mode == model.VerificationModeDeep && taskType != model.BackupTaskTypeFile && taskType != model.BackupTaskTypeSQLite {
		return apperror.BadRequest("VERIFY_DEEP_UNSUPPORTED", "深度验证仅支持文件和 SQLite 备份，请选择快速验证", nil)
	}
	return nil
}

// Start 触发一次验证。创建 VerificationRecord → 异步本地执行。
func (s *VerificationService) Start(ctx context.Context, backupRecordID uint, mode, triggeredBy string) (*VerificationRecordDetail, error) {
	release, err := acquireBackupUse(s.records, backupRecordID)
	if err != nil {
		return nil, err
	}
	defer release()
	record, err := s.records.FindByID(ctx, backupRecordID)
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_GET_FAILED", "无法获取备份记录", err)
	}
	if record == nil {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", nil)
	}
	if record.Status != model.BackupRecordStatusSuccess {
		return nil, apperror.BadRequest("VERIFY_SOURCE_INVALID", "只能验证状态为成功的备份记录", nil)
	}
	task, err := s.tasks.FindByID(ctx, record.TaskID)
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_GET_FAILED", "无法获取关联任务", err)
	}
	if task == nil {
		return nil, apperror.New(404, "BACKUP_TASK_NOT_FOUND", "关联的备份任务不存在", nil)
	}
	source, err := readBackupSource(record)
	if err != nil {
		return nil, err
	}
	if kind := recordedType(record, source); kind != "" {
		// 隔离验证读取归档本身，任务改过类型后仍应使用备份当时的验证器。
		original := *task
		original.Type = kind
		task = &original
	}
	// 集群场景保护：跨节点 local_disk 备份 Master 取不到 → 拒绝并提示
	if err := s.validateClusterAccessible(ctx, record); err != nil {
		return nil, err
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = model.VerificationModeQuick
	}
	if mode != model.VerificationModeQuick && mode != model.VerificationModeDeep {
		return nil, apperror.BadRequest("VERIFY_MODE_INVALID", "不支持的验证模式", nil)
	}
	if err := validateVerificationMode(task.Type, mode, record.MySQLCheckpoint != "" || record.BackupKind == model.BackupKindBinlog); err != nil {
		return nil, err
	}
	startedAt := s.now()
	verification := &model.VerificationRecord{
		BackupRecordID: backupRecordID,
		TaskID:         record.TaskID,
		NodeID:         record.NodeID,
		Mode:           mode,
		Status:         model.VerificationRecordStatusRunning,
		StartedAt:      startedAt,
		TriggeredBy:    strings.TrimSpace(triggeredBy),
	}
	if err := s.verifications.Create(ctx, verification); err != nil {
		return nil, apperror.Internal("VERIFY_RECORD_CREATE_FAILED", "无法创建验证记录", err)
	}
	run := func(runCtx context.Context) {
		s.executeLocally(runCtx, verification.ID, task, record, mode)
	}
	if !s.async(run) {
		message := "服务正在关闭，验证任务未启动"
		persistCtx, cancel := finalizationContext(ctx)
		defer cancel()
		if finalizeErr := s.finalize(persistCtx, verification.ID, model.VerificationRecordStatusFailed, message, "", ""); finalizeErr != nil {
			return nil, apperror.Internal("VERIFY_FINALIZE_FAILED", "无法写回验证失败状态", finalizeErr)
		}
		return nil, backgroundTaskUnavailable("VERIFY_SERVICE_SHUTTING_DOWN")
	}
	return s.getDetail(ctx, verification.ID)
}

// validateClusterAccessible 复刻 BackupExecutionService 的跨节点 local_disk 保护。
// 避免 Master 端在错误机器下载/校验到假数据。
func (s *VerificationService) validateClusterAccessible(ctx context.Context, record *model.BackupRecord) error {
	return validateCrossNodeLocalDisk(ctx, s.nodeRepo, s.targets, record,
		"VERIFY_CROSS_NODE_LOCAL_DISK", "验证")
}

// executeLocally 异步执行验证：下载 → 解密 → 解压 → 按类型校验。
func (s *VerificationService) executeLocally(ctx context.Context, verID uint, task *model.BackupTask, backupRecord *model.BackupRecord, mode string) {
	logger := backup.NewExecutionLogger(verID, s.logHub)
	status := model.VerificationRecordStatusFailed
	errMessage := ""
	summary := ""

	defer func() {
		persistCtx, cancel := finalizationContext(ctx)
		defer cancel()
		if finalizeErr := s.finalize(persistCtx, verID, status, errMessage, summary, logger.String()); finalizeErr != nil {
			logger.Errorf("写回验证记录失败：%v", finalizeErr)
			s.logHub.Complete(verID, model.VerificationRecordStatusFailed)
			return
		}
		defer s.logHub.Complete(verID, status)
		if status == model.VerificationRecordStatusSuccess && s.events != nil {
			if err := s.events.Publish(persistCtx, "verify_success", "", task.Name, map[string]any{
				"taskId": task.ID, "backupRecordId": backupRecord.ID, "verifyId": verID,
			}); err != nil {
				logger.Warnf("推送验证结果失败：%v", err)
			}
		}
		// 失败时推送通知（best-effort）
		if status == model.VerificationRecordStatusFailed && s.notifier != nil {
			if record, findErr := s.verifications.FindByID(persistCtx, verID); findErr != nil {
				logger.Warnf("读取验证记录以发送通知失败：%v", findErr)
			} else if record != nil {
				if notifyErr := s.notifier.NotifyVerificationResult(persistCtx, task, record); notifyErr != nil {
					logger.Warnf("发送验证失败通知失败：%v", notifyErr)
				}
			}
		}
	}()

	if !acquireBackgroundSlot(ctx, s.semaphore) {
		errMessage = ctx.Err().Error()
		logger.Warnf("等待验证执行槽时任务被取消：%v", ctx.Err())
		return
	}
	defer func() { <-s.semaphore }()

	logger.Infof("开始验证备份记录 #%d（模式：%s）", backupRecord.ID, mode)

	if err := os.MkdirAll(s.tempDir, 0o755); err != nil {
		errMessage = err.Error()
		logger.Errorf("创建验证临时父目录失败：%v", err)
		return
	}
	sandbox, err := os.MkdirTemp(s.tempDir, "verify-*")
	if err != nil {
		errMessage = err.Error()
		logger.Errorf("创建沙箱目录失败：%v", err)
		return
	}
	defer func() {
		if err := removeVerificationSandbox(sandbox); err != nil {
			logger.Warnf("清理验证临时目录失败：%v", err)
		}
	}()

	if mode == model.VerificationModeDeep && task.Type == model.BackupTaskTypeFile {
		summary, err = s.verifyFiles(ctx, backupRecord, sandbox, logger)
		if err != nil {
			errMessage = err.Error()
			summary = "隔离恢复演练失败"
			logger.Errorf("演练失败：%v", err)
			return
		}
		status = model.VerificationRecordStatusSuccess
		logger.Infof("%s", summary)
		return
	}
	provider, err := resolveStorageProvider(ctx, s.targets, s.storageRegistry, s.cipher, backupRecord.StorageTargetID)
	if err != nil {
		errMessage = err.Error()
		logger.Errorf("获取存储目标失败：%v", err)
		return
	}
	defer closeExecutionStorage(ctx, provider, logger)
	if backupRecord.BackupKind == model.BackupKindRepository {
		logger.Infof("验证 CDC 仓库快照及全部引用块：%s", backupRecord.StoragePath)
		report, verifyErr := backup.NewRepositoryStore(s.cipher.Key()).Verify(ctx, provider, backupRecord.StoragePath, backupRecord.Checksum)
		if verifyErr != nil {
			errMessage = verifyErr.Error()
			summary = "CDC 仓库完整性校验失败"
			logger.Errorf("验证未通过：%v", verifyErr)
			return
		}
		status = model.VerificationRecordStatusSuccess
		summary = fmt.Sprintf("CDC 仓库完整性校验通过：%d 个条目、%d 个唯一块、%d bytes", report.Entries, report.Chunks, report.Bytes)
		logger.Infof("%s", summary)
		return
	}
	preparedPath, err := downloadPreparedArtifact(ctx, provider, s.cipher, backupRecord, sandbox, logger)
	if err != nil {
		errMessage = err.Error()
		summary = "归档预检失败"
		logger.Errorf("准备归档失败：%v", err)
		return
	}
	// 按任务类型做结构校验（外层 SHA-256 已在上方单独校验）。
	var report *backup.VerifyReport
	var verifyErr error
	if mode == model.VerificationModeDeep && task.Type == model.BackupTaskTypeSQLite {
		logger.Infof("对隔离副本执行 SQLite integrity_check")
		report, verifyErr = backup.VerifySQLiteIntegrity(ctx, preparedPath)
	} else {
		report, verifyErr = s.verifyByType(ctx, task.Type, preparedPath, logger)
	}
	if verifyErr != nil {
		errMessage = verifyErr.Error()
		if report != nil && report.Detail != "" {
			summary = report.Detail
		}
		logger.Errorf("验证未通过：%v", verifyErr)
		return
	}
	status = model.VerificationRecordStatusSuccess
	if report != nil {
		summary = report.Detail
	}
	logger.Infof("验证通过：%s", summary)
}

// verifyByType 按任务类型分派到对应 Verify* 结构校验策略（不含 SHA-256 比对）。
func (s *VerificationService) verifyByType(ctx context.Context, taskType, artifactPath string, logger *backup.ExecutionLogger) (*backup.VerifyReport, error) {
	switch strings.ToLower(strings.TrimSpace(taskType)) {
	case "file":
		logger.Infof("执行文件归档校验")
		return backup.VerifyTarArchive(artifactPath, "")
	case "sqlite":
		logger.Infof("执行 SQLite 文件头校验")
		return backup.VerifySQLiteFile(artifactPath)
	case "mysql":
		logger.Infof("执行 MySQL dump 校验")
		return backup.VerifyMySQLDump(artifactPath)
	case "postgresql":
		logger.Infof("执行 PostgreSQL dump 校验")
		return backup.VerifyPostgreSQLDump(artifactPath)
	case "saphana":
		logger.Infof("执行 SAP HANA 归档校验")
		return backup.VerifySAPHANAArchive(ctx, artifactPath)
	default:
		return nil, fmt.Errorf("unsupported task type for verification: %s", taskType)
	}
}

func (s *VerificationService) finalize(ctx context.Context, verID uint, status, errMessage, summary, logContent string) error {
	record, err := s.verifications.FindByID(ctx, verID)
	if err != nil {
		return err
	}
	if record == nil {
		return fmt.Errorf("verification record %d not found", verID)
	}
	completedAt := s.now()
	record.Status = status
	record.ErrorMessage = strings.TrimSpace(errMessage)
	if strings.TrimSpace(summary) != "" {
		record.Summary = summary
	}
	if strings.TrimSpace(logContent) != "" {
		record.LogContent = strings.TrimSpace(logContent)
	}
	record.DurationSeconds = int(completedAt.Sub(record.StartedAt).Seconds())
	record.CompletedAt = &completedAt
	if err := s.verifications.Update(ctx, record); err != nil {
		return err
	}
	s.metrics.ObserveVerify(status)
	return nil
}

func (s *VerificationService) Get(ctx context.Context, id uint) (*VerificationRecordDetail, error) {
	return s.getDetail(ctx, id)
}

func (s *VerificationService) Page(ctx context.Context, input VerificationRecordListInput, page, size int) (*RecordPage[VerificationRecordSummary], error) {
	input.Status = strings.TrimSpace(input.Status)
	return loadRecordPage(input.Status, page, size, func() (map[string]int64, error) {
		scope := repository.VerificationRecordListOptions(input)
		scope.Status = ""
		return s.verifications.CountByStatus(ctx, scope)
	}, func(limit, offset int) ([]VerificationRecordSummary, error) {
		input.Limit, input.Offset = limit, offset
		return s.List(ctx, input)
	})
}

func (s *VerificationService) List(ctx context.Context, input VerificationRecordListInput) ([]VerificationRecordSummary, error) {
	input.Status = strings.TrimSpace(input.Status)
	items, err := s.verifications.List(ctx, repository.VerificationRecordListOptions(input))
	if err != nil {
		return nil, apperror.Internal("VERIFY_RECORD_LIST_FAILED", "无法获取验证记录列表", err)
	}
	result := make([]VerificationRecordSummary, 0, len(items))
	for i := range items {
		result = append(result, toVerificationSummary(&items[i]))
	}
	return result, nil
}

// LatestByTask 返回任务的最近一次验证记录（nil 表示未验证过）。
// 用于任务详情页显示"最近验证状态"。
func (s *VerificationService) LatestByTask(ctx context.Context, taskID uint) (*VerificationRecordSummary, error) {
	item, err := s.verifications.FindLatestByTask(ctx, taskID)
	if err != nil {
		return nil, apperror.Internal("VERIFY_RECORD_GET_FAILED", "无法获取最新验证记录", err)
	}
	if item == nil {
		return nil, nil
	}
	summary := toVerificationSummary(item)
	return &summary, nil
}

func (s *VerificationService) SubscribeLogs(ctx context.Context, id uint, buffer int) (<-chan backup.LogEvent, func(), error) {
	return subscribeRecordLogs(s.logHub, id, buffer, func() (string, error) {
		record, err := s.verifications.FindByID(ctx, id)
		if err != nil {
			return "", apperror.Internal("VERIFY_RECORD_GET_FAILED", "无法获取验证记录", err)
		}
		if record == nil {
			return "", apperror.New(404, "VERIFY_RECORD_NOT_FOUND", "验证记录不存在", nil)
		}
		return record.Status, nil
	})
}

func (s *VerificationService) getDetail(ctx context.Context, id uint) (*VerificationRecordDetail, error) {
	record, err := s.verifications.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("VERIFY_RECORD_GET_FAILED", "无法获取验证记录详情", err)
	}
	if record == nil {
		return nil, apperror.New(404, "VERIFY_RECORD_NOT_FOUND", "验证记录不存在", nil)
	}
	detail := &VerificationRecordDetail{
		VerificationRecordSummary: toVerificationSummary(record),
		LogContent:                record.LogContent,
	}
	if record.Status == model.VerificationRecordStatusRunning && s.logHub != nil {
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

func toVerificationSummary(item *model.VerificationRecord) VerificationRecordSummary {
	summary := VerificationRecordSummary{
		ID:              item.ID,
		BackupRecordID:  item.BackupRecordID,
		TaskID:          item.TaskID,
		TaskName:        item.Task.Name,
		NodeID:          item.NodeID,
		Mode:            item.Mode,
		Status:          item.Status,
		Summary:         item.Summary,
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
