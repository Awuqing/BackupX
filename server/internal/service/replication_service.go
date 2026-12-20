package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/metrics"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	"go.uber.org/zap"
)

// ReplicationService 实现备份复制（3-2-1 规则核心）。
// 语义：把源备份对象从 source storage target 镜像到 dest target，保持 StoragePath。
//
// 触发路径：
//  1. 自动：BackupExecutionService 备份成功后调用 TriggerAutoReplication
//  2. 手动：前端通过 BackupRecord 详情页触发 Start
//
// 执行模型：异步 + 节点无关（复制在 Master 本地 download → upload）。
// 跨节点 local_disk 场景不支持（与 Download/Delete 保护一致）。
type ReplicationService struct {
	replications    repository.ReplicationRecordRepository
	records         repository.BackupRecordRepository
	targets         repository.StorageTargetRepository
	nodeRepo        repository.NodeRepository
	storageRegistry *storage.Registry
	cipher          *codec.ConfigCipher
	eventDispatcher EventDispatcher
	events          *EventBroadcaster
	tempDir         string
	semaphore       chan struct{}
	activeUploads   sync.Map // replicationDestination → struct{}，包含等待并发槽的任务
	async           func(func(context.Context)) bool
	now             func() time.Time
	metrics         *metrics.Metrics
	logger          *zap.Logger
}

type replicationDestination struct {
	targetID uint
	path     string
}

// SetMetrics 注入 Prometheus 采集器。
func (s *ReplicationService) SetMetrics(m *metrics.Metrics) {
	s.metrics = m
}

// SetBroadcaster 复制成功只通知在线控制台。
func (s *ReplicationService) SetBroadcaster(events *EventBroadcaster) {
	s.events = events
}

func (s *ReplicationService) SetLogger(logger *zap.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// SetBackgroundRunner binds replication work to the application lifecycle.
func (s *ReplicationService) SetBackgroundRunner(runner BackgroundRunner) {
	if runner != nil {
		s.async = runner.Go
	}
}

func NewReplicationService(
	replications repository.ReplicationRecordRepository,
	records repository.BackupRecordRepository,
	targets repository.StorageTargetRepository,
	nodeRepo repository.NodeRepository,
	storageRegistry *storage.Registry,
	cipher *codec.ConfigCipher,
	tempDir string,
	maxConcurrent int,
) *ReplicationService {
	if tempDir == "" {
		tempDir = "/tmp/backupx-replicate"
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	return &ReplicationService{
		replications:    replications,
		records:         records,
		targets:         targets,
		nodeRepo:        nodeRepo,
		storageRegistry: storageRegistry,
		cipher:          cipher,
		tempDir:         tempDir,
		semaphore:       make(chan struct{}, maxConcurrent),
		async:           runDetached,
		now:             func() time.Time { return time.Now().UTC() },
		logger:          zap.NewNop(),
	}
}

func (s *ReplicationService) SetEventDispatcher(dispatcher EventDispatcher) {
	s.eventDispatcher = dispatcher
}

// ReplicationRecordSummary 列表项。
type ReplicationRecordSummary struct {
	ID               uint       `json:"id"`
	BackupRecordID   uint       `json:"backupRecordId"`
	TaskID           uint       `json:"taskId"`
	SourceTargetID   uint       `json:"sourceTargetId"`
	SourceTargetName string     `json:"sourceTargetName"`
	DestTargetID     uint       `json:"destTargetId"`
	DestTargetName   string     `json:"destTargetName"`
	Status           string     `json:"status"`
	StoragePath      string     `json:"storagePath"`
	FileSize         int64      `json:"fileSize"`
	Checksum         string     `json:"checksum"`
	ErrorMessage     string     `json:"errorMessage"`
	DurationSeconds  int        `json:"durationSeconds"`
	TriggeredBy      string     `json:"triggeredBy"`
	StartedAt        time.Time  `json:"startedAt"`
	CompletedAt      *time.Time `json:"completedAt,omitempty"`
}

type ReplicationRecordListInput repository.ReplicationRecordListOptions

// TriggerAutoReplication 备份成功钩子：根据 task.ReplicationTargetIDs 自动派发复制。
// best-effort：单个目标失败不影响其他。
func (s *ReplicationService) TriggerAutoReplication(ctx context.Context, task *model.BackupTask, record *model.BackupRecord) {
	if task == nil || record == nil {
		return
	}
	destIDs := model.ParseTaskIDs(task.ReplicationTargetIDs)
	if len(destIDs) == 0 {
		return
	}
	// 跨节点 local_disk 场景保护：Master 无法访问远程节点本地文件
	if err := s.validateClusterAccessible(ctx, record); err != nil {
		s.logger.Warn("automatic replication skipped: source is not accessible", zap.Uint("backup_record_id", record.ID), zap.Error(err))
		return
	}
	for _, destID := range destIDs {
		if destID == record.StorageTargetID {
			continue // 源与目标相同，跳过
		}
		if _, err := s.Start(ctx, record.ID, destID, "system"); err != nil {
			s.logger.Warn("automatic replication start failed", zap.Uint("backup_record_id", record.ID), zap.Uint("dest_target_id", destID), zap.Error(err))
		}
	}
}

// Start 开始一次复制。同步创建 ReplicationRecord → 异步执行。
func (s *ReplicationService) Start(ctx context.Context, backupRecordID, destTargetID uint, triggeredBy string) (*ReplicationRecordSummary, error) {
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
		return nil, apperror.BadRequest("REPLICATION_SOURCE_INVALID", "只能复制成功的备份记录", nil)
	}
	if record.BackupKind == model.BackupKindRepository {
		return nil, apperror.BadRequest("REPLICATION_REPOSITORY_UNSUPPORTED", "CDC 快照依赖完整仓库，请在备份任务中选择多个存储目标", nil)
	}
	if strings.TrimSpace(record.StoragePath) == "" {
		return nil, apperror.BadRequest("REPLICATION_SOURCE_INVALID", "备份记录缺少源对象路径", nil)
	}
	if destTargetID == 0 || destTargetID == record.StorageTargetID {
		return nil, apperror.BadRequest("REPLICATION_DEST_INVALID", "目标存储无效或与源相同", nil)
	}
	if strings.TrimSpace(record.StorageUploadResults) != "" {
		var copies []StorageUploadResultItem
		if err := json.Unmarshal([]byte(record.StorageUploadResults), &copies); err != nil {
			return nil, apperror.Internal("REPLICATION_SOURCE_INVALID", "无法确认已有备份副本", err)
		}
		for _, copy := range copies {
			if copy.StorageTargetID == destTargetID && copy.Status == model.BackupRecordStatusSuccess {
				return nil, apperror.Conflict("REPLICATION_DEST_HAS_BACKUP", "该存储已在备份时写入成功，不能覆盖原始副本", nil)
			}
		}
	}
	if err := s.validateClusterAccessible(ctx, record); err != nil {
		return nil, err
	}
	dest, err := s.targets.FindByID(ctx, destTargetID)
	if err != nil || dest == nil {
		return nil, apperror.BadRequest("REPLICATION_DEST_INVALID", "目标存储不存在", err)
	}
	if !dest.Enabled {
		return nil, apperror.BadRequest("REPLICATION_DEST_DISABLED", "目标存储已禁用", nil)
	}
	startedAt := s.now()
	rep := &model.ReplicationRecord{
		BackupRecordID: backupRecordID,
		TaskID:         record.TaskID,
		SourceTargetID: record.StorageTargetID,
		DestTargetID:   destTargetID,
		Status:         model.ReplicationStatusRunning,
		StoragePath:    record.StoragePath,
		TriggeredBy:    strings.TrimSpace(triggeredBy),
		StartedAt:      startedAt,
	}
	key := replicationDestination{targetID: destTargetID, path: record.StoragePath}
	if _, busy := s.activeUploads.LoadOrStore(key, struct{}{}); busy {
		return nil, apperror.Conflict("REPLICATION_IN_PROGRESS", "此目标路径已有复制任务，请等待任务结束", nil)
	}
	if err := s.checkDestinationOwner(ctx, rep); err != nil {
		s.activeUploads.Delete(key)
		return nil, err
	}
	if err := s.replications.Create(ctx, rep); err != nil {
		s.activeUploads.Delete(key)
		return nil, apperror.Internal("REPLICATION_CREATE_FAILED", "无法创建复制记录", err)
	}
	repForRun := *rep
	expectedSize, expectedChecksum := record.FileSize, strings.TrimSpace(record.Checksum)
	if !s.async(func(runCtx context.Context) {
		defer s.activeUploads.Delete(key)
		s.executeReplication(runCtx, &repForRun, dest, expectedSize, expectedChecksum)
	}) {
		s.activeUploads.Delete(key)
		message := "服务正在关闭，复制任务未启动"
		persistCtx, cancel := finalizationContext(ctx)
		defer cancel()
		if finalizeErr := s.finalizeReplication(persistCtx, rep, model.ReplicationStatusFailed, message, 0); finalizeErr != nil {
			return nil, apperror.Internal("REPLICATION_FINALIZE_FAILED", "无法写回复制失败状态", finalizeErr)
		}
		return nil, backgroundTaskUnavailable("REPLICATION_SERVICE_SHUTTING_DOWN")
	}
	summary := s.toSummary(rep, "", dest.Name)
	return &summary, nil
}

// executeReplication 实际执行：下载源对象到本地临时文件 → 上传到目标存储。
func (s *ReplicationService) executeReplication(ctx context.Context, rep *model.ReplicationRecord, dest *model.StorageTarget, expectedSize int64, expectedChecksum string) {
	if rep == nil {
		s.logger.Error("replication record is nil")
		return
	}
	status := model.ReplicationStatusFailed
	errMessage := ""
	fileSize := int64(0)

	defer func() {
		persistCtx, cancel := finalizationContext(ctx)
		defer cancel()
		if finalizeErr := s.finalizeReplication(persistCtx, rep, status, errMessage, fileSize); finalizeErr != nil {
			s.logger.Error("finalize replication record failed", zap.Uint("replication_id", rep.ID), zap.Error(finalizeErr))
			return
		}
		s.metrics.ObserveReplication(status)
		if status == model.ReplicationStatusSuccess && s.events != nil {
			if err := s.events.Publish(persistCtx, "replication_success", "", "", map[string]any{
				"replicationId": rep.ID, "backupRecordId": rep.BackupRecordID, "taskId": rep.TaskID,
				"sourceTargetId": rep.SourceTargetID, "destTargetId": rep.DestTargetID,
			}); err != nil {
				s.logger.Warn("publish replication result failed", zap.Uint("replication_id", rep.ID), zap.Error(err))
			}
		}
		if status == model.ReplicationStatusFailed {
			if dispatchErr := s.dispatchFailed(persistCtx, rep, errMessage); dispatchErr != nil {
				s.logger.Warn("dispatch replication failure event failed", zap.Uint("replication_id", rep.ID), zap.Error(dispatchErr))
			}
		}
	}()

	if !acquireBackgroundSlot(ctx, s.semaphore) {
		errMessage = ctx.Err().Error()
		return
	}
	defer func() { <-s.semaphore }()

	if err := s.checkReplicationWrite(ctx, dest, rep.BackupRecordID, expectedSize); err != nil {
		errMessage = appErrorMessage(err)
		return
	}
	if err := os.MkdirAll(s.tempDir, 0o755); err != nil {
		errMessage = err.Error()
		return
	}
	file, err := os.CreateTemp(s.tempDir, "replicate-*")
	if err != nil {
		errMessage = fmt.Sprintf("创建复制临时文件失败: %v", err)
		return
	}
	defer func() {
		if cleanupErr := errors.Join(file.Close(), os.Remove(file.Name())); cleanupErr != nil {
			s.logger.Warn("clean up replication file failed", zap.Uint("replication_id", rep.ID), zap.Error(cleanupErr))
		}
	}()

	sourceProvider, err := s.resolveProvider(ctx, rep.SourceTargetID)
	if err != nil {
		errMessage = err.Error()
		return
	}
	reader, err := storage.OpenDownload(ctx, sourceProvider, rep.StoragePath)
	if err != nil {
		errMessage = fmt.Sprintf("下载源对象失败: %v", err)
		return
	}
	// 下载时就校验，避免将已损坏的源文件覆盖到可用的副本上。
	source := newHashingReader(reader)
	size, copyErr := io.Copy(file, source)
	if err := errors.Join(copyErr, reader.Close()); err != nil {
		errMessage = fmt.Sprintf("下载源对象失败: %v", err)
		return
	}
	if expectedSize > 0 && size != expectedSize {
		errMessage = fmt.Sprintf("复制源大小不匹配，预期 %d bytes，实际 %d bytes", expectedSize, size)
		return
	}
	checksum := source.Sum()
	if expectedChecksum != "" && !strings.EqualFold(checksum, expectedChecksum) {
		errMessage = "复制源 SHA-256 不匹配，已停止上传"
		return
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		errMessage = fmt.Sprintf("读取复制临时文件失败: %v", err)
		return
	}
	// 排队、下载期间其他任务可能写入同一目标。旧记录的大小也可能缺失。
	if err := s.checkReplicationWrite(ctx, dest, rep.BackupRecordID, size); err != nil {
		errMessage = appErrorMessage(err)
		return
	}
	if err := s.checkDestinationOwner(ctx, rep); err != nil {
		errMessage = appErrorMessage(err)
		return
	}
	destProvider, err := storageProviderFromTarget(ctx, s.storageRegistry, s.cipher, dest)
	if err != nil {
		errMessage = err.Error()
		return
	}
	defer closeStorage(ctx, destProvider, s.logger)
	transmitted := newHashingReader(file)
	meta := map[string]string{
		"replicationId": strconv.FormatUint(uint64(rep.ID), 10),
		"sourceRecord":  strconv.FormatUint(uint64(rep.BackupRecordID), 10),
	}
	if err := destProvider.Upload(ctx, rep.StoragePath, transmitted, size, meta); err != nil {
		errMessage = fmt.Sprintf("上传到目标存储失败: %v", err)
		return
	}
	if transmitted.n != size || transmitted.Sum() != checksum {
		errMessage = "复制上传流与源文件不一致"
		return
	}
	fileSize = size
	rep.Checksum = checksum
	status = model.ReplicationStatusSuccess
}

func (s *ReplicationService) checkDestinationOwner(ctx context.Context, rep *model.ReplicationRecord) error {
	taken, err := s.records.ReplicationDestinationTaken(ctx, rep.BackupRecordID, rep.DestTargetID, rep.StoragePath)
	if err != nil {
		return apperror.Internal("REPLICATION_DEST_CHECK_FAILED", "无法确认目标路径归属，已停止复制", err)
	}
	if taken {
		return apperror.Conflict("REPLICATION_DEST_OCCUPIED", "目标路径已有其他归档或副本，请选择其他存储目标", nil)
	}
	return nil
}

func (s *ReplicationService) checkReplicationWrite(ctx context.Context, dest *model.StorageTarget, recordID uint, size int64) error {
	if err := recheckWriteTarget(ctx, s.targets, dest); err != nil {
		return err
	}
	// 相同备份重试时覆盖原副本，不重复扣减其额度。
	return checkTargetQuota(ctx, s.records, dest, recordID, size)
}

func (s *ReplicationService) resolveProvider(ctx context.Context, targetID uint) (storage.StorageProvider, error) {
	return resolveStorageProvider(ctx, s.targets, s.storageRegistry, s.cipher, targetID)
}

// validateClusterAccessible 拒绝跨节点 local_disk 源（Master 无法拉取）。
func (s *ReplicationService) validateClusterAccessible(ctx context.Context, record *model.BackupRecord) error {
	return validateCrossNodeLocalDisk(ctx, s.nodeRepo, s.targets, record,
		"REPLICATION_CROSS_NODE_LOCAL_DISK", "复制。请改用云存储作为主备份")
}

func (s *ReplicationService) finalizeReplication(ctx context.Context, rep *model.ReplicationRecord, status, message string, fileSize int64) error {
	completedAt := s.now()
	rep.Status = status
	rep.FileSize = fileSize
	rep.ErrorMessage = strings.TrimSpace(message)
	rep.DurationSeconds = int(completedAt.Sub(rep.StartedAt).Seconds())
	rep.CompletedAt = &completedAt
	return s.replications.Update(ctx, rep)
}

func (s *ReplicationService) dispatchFailed(ctx context.Context, rep *model.ReplicationRecord, message string) error {
	if s.eventDispatcher == nil || rep == nil {
		return nil
	}
	title := "BackupX 备份复制失败"
	body := fmt.Sprintf("备份记录：#%d\n源 → 目标：#%d → #%d\n错误：%s", rep.BackupRecordID, rep.SourceTargetID, rep.DestTargetID, message)
	fields := map[string]any{
		"replicationId":  rep.ID,
		"backupRecordId": rep.BackupRecordID,
		"taskId":         rep.TaskID,
		"sourceTargetId": rep.SourceTargetID,
		"destTargetId":   rep.DestTargetID,
		"error":          message,
	}
	return s.eventDispatcher.DispatchEvent(ctx, model.NotificationEventReplicationFailed, title, body, fields)
}

// List / Get / toSummary
func (s *ReplicationService) Page(ctx context.Context, input ReplicationRecordListInput, page, size int) (*RecordPage[ReplicationRecordSummary], error) {
	input.Status = strings.TrimSpace(input.Status)
	return loadRecordPage(input.Status, page, size, func() (map[string]int64, error) {
		scope := repository.ReplicationRecordListOptions(input)
		scope.Status = ""
		return s.replications.CountByStatus(ctx, scope)
	}, func(limit, offset int) ([]ReplicationRecordSummary, error) {
		input.Limit, input.Offset = limit, offset
		return s.List(ctx, input)
	})
}

func (s *ReplicationService) List(ctx context.Context, input ReplicationRecordListInput) ([]ReplicationRecordSummary, error) {
	input.Status = strings.TrimSpace(input.Status)
	items, err := s.replications.List(ctx, repository.ReplicationRecordListOptions(input))
	if err != nil {
		return nil, apperror.Internal("REPLICATION_LIST_FAILED", "无法获取复制记录", err)
	}
	result := make([]ReplicationRecordSummary, 0, len(items))
	for i := range items {
		item := items[i]
		result = append(result, s.toSummary(&item, item.SourceTarget.Name, item.DestTarget.Name))
	}
	return result, nil
}

func (s *ReplicationService) Get(ctx context.Context, id uint) (*ReplicationRecordSummary, error) {
	item, err := s.replications.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("REPLICATION_GET_FAILED", "无法获取复制记录", err)
	}
	if item == nil {
		return nil, apperror.New(404, "REPLICATION_NOT_FOUND", "复制记录不存在", nil)
	}
	summary := s.toSummary(item, item.SourceTarget.Name, item.DestTarget.Name)
	return &summary, nil
}

func (s *ReplicationService) toSummary(rep *model.ReplicationRecord, sourceName, destName string) ReplicationRecordSummary {
	return ReplicationRecordSummary{
		ID: rep.ID, BackupRecordID: rep.BackupRecordID, TaskID: rep.TaskID,
		SourceTargetID: rep.SourceTargetID, SourceTargetName: sourceName,
		DestTargetID: rep.DestTargetID, DestTargetName: destName,
		Status: rep.Status, StoragePath: rep.StoragePath, FileSize: rep.FileSize,
		Checksum: rep.Checksum, ErrorMessage: rep.ErrorMessage, DurationSeconds: rep.DurationSeconds,
		TriggeredBy: rep.TriggeredBy, StartedAt: rep.StartedAt, CompletedAt: rep.CompletedAt,
	}
}
