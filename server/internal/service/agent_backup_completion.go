package service

import (
	"context"
	"encoding/json"
	"errors"
	"path"

	"backupx/server/internal/backup"
	"backupx/server/internal/backup/retention"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"go.uber.org/zap"
)

// AfterAgentBackup 仅由成功更新 running 记录的调用方触发。重复回执和并发超时
// 共用相同的条件更新，不会重复上报。清理和通知不占用 Agent 的回执请求。
func (s *BackupExecutionService) AfterAgentBackup(ctx context.Context, task *model.BackupTask, record *model.BackupRecord) {
	if task == nil || record == nil || record.CompletedAt == nil || !isBackupRecordTerminal(record.Status) {
		return
	}
	elapsed := record.CompletedAt.Sub(record.StartedAt).Seconds()
	s.metrics.ObserveTaskRun(task.Type, record.Status, max(elapsed, 0), record.FileSize)
	run := func(runCtx context.Context) {
		log := backup.NewExecutionLogger(record.ID, nil)
		if record.Status == model.BackupRecordStatusSuccess && s.retention != nil {
			s.cleanupAgentBackups(runCtx, task, record, log)
		}
		s.notifyAndLog(runCtx, task, record, log, true)
	}
	if !s.async(run) {
		// 应用正在关闭，仍尝试在独立收尾时限内通知，清理留到下一次成功备份。
		s.notifyAndLog(ctx, task, record, backup.NewExecutionLogger(record.ID, nil), true)
	}
}

// 上传不完整时保留全部历史。仅自动轮转当前任务已成功写入的目标和记录专属路径。
func (s *BackupExecutionService) cleanupAgentBackups(ctx context.Context, task *model.BackupTask, current *model.BackupRecord, log *backup.ExecutionLogger) {
	objects, err := current.StoredObjects()
	ids := collectTargetIDs(task)
	if err != nil || len(ids) == 0 || len(objects) != len(ids) {
		log.Warnf("未确认全部存储目标已写入新备份，本次保留所有历史记录")
		return
	}
	targets := make(map[uint]bool, len(ids))
	for _, id := range ids {
		targets[id] = true
	}
	// 关联表的读取顺序不固定。比较集合，不把目标顺序变化视作部分上传。
	if current.PlannedTargetIDs != "" {
		planned := model.ParseTaskIDs(current.PlannedTargetIDs)
		matched := 0
		for _, id := range planned {
			if targets[id] {
				matched++
			}
		}
		if matched != len(ids) || matched != len(planned) || encodeUintCSV(planned) != current.PlannedTargetIDs {
			log.Warnf("备份目标已变更，本次保留所有历史记录")
			return
		}
	}
	valid := func(r *model.BackupRecord, copies []model.BackupObject) bool {
		for _, obj := range copies {
			if !targets[obj.StorageTargetID] || obj.StoragePath != backup.BuildRecordStorageKey(task.Type, r.StartedAt, r.ID, path.Base(obj.StoragePath)) {
				return false
			}
		}
		return len(copies) > 0
	}
	if !valid(current, objects) {
		log.Warnf("存储位置不属于本次备份，本次保留所有历史记录")
		return
	}
	// 在途记录已不再是可用的成功备份，失败和超时的副本仍需续清。
	pending, err := s.records.List(ctx, repository.BackupRecordListOptions{TaskID: &task.ID, Status: model.BackupRecordStatusDeleting, SummaryOnly: true})
	if err != nil {
		log.Warnf("无法读取待完成的清理计划，暂停自动轮转")
		return
	}
	result, err := s.retention.CleanupRecords(ctx, task, func(old *model.BackupRecord, copies []model.BackupObject) error {
		if old.ID >= current.ID || old.BackupKind == model.BackupKindRepository || !valid(old, copies) {
			return errors.New("历史备份与本次目标或归档类型不一致")
		}
		// 与手动删除共用逐副本预检。直写磁盘委托原节点，不能用 Master 上的同名路径代替。
		providers := make(map[uint]storage.StorageProvider)
		defer s.closeProviders(ctx, providers)
		plan, err := s.prepareObjectRemoval(ctx, old, copies, providers)
		if err != nil {
			return err
		}
		for _, item := range plan.objects {
			if item.command != nil {
				return s.queueAgentRetention(ctx, old, plan)
			}
		}
		if old.RetentionPlan != "" {
			return errors.New("原节点的清理命令尚未完成，不能改由 Master 清理")
		}
		return s.removePreparedRecord(ctx, plan)
	}, pending...)
	logRetention(log, result, err)
}

// 混合目标也要先持久化清理状态，再执行任何不可撤销的删除。
// 重试已有计划时，只重派失败或超时的副本。
func (s *BackupExecutionService) queueAgentRetention(ctx context.Context, old *model.BackupRecord, plan *recordRemoval) error {
	queue, ok := s.agentDispatcher.(interface {
		enqueueRetention(context.Context, *model.BackupRecord, []removalObject) (bool, error)
	})
	if !ok {
		return errors.New("当前调度器不支持跟踪清理回执")
	}
	done, err := queue.enqueueRetention(ctx, old, plan.objects)
	if err != nil || done {
		return err
	}
	return retention.ErrPending
}

func (s *AgentService) enqueueRetention(ctx context.Context, old *model.BackupRecord, objects []removalObject) (bool, error) {
	commands := make(map[uint]*model.AgentCommand)
	versions := make(map[uint]string, len(objects))
	local := make(map[uint]removalObject)
	for _, item := range objects {
		versions[item.StorageTargetID] = item.version
		if item.command == nil {
			local[item.StorageTargetID] = item
			continue
		}
		body, err := json.Marshal(item.command)
		if err != nil {
			return false, err
		}
		cmd := &model.AgentCommand{
			NodeID: old.NodeID, Type: model.AgentCommandTypeDeleteStorageObject,
			Status: model.AgentCommandStatusPending, RetentionRecordID: old.ID,
		}
		if err := s.protectCommand(cmd, body); err != nil {
			return false, err
		}
		commands[item.StorageTargetID] = cmd
	}
	pending, done, err := s.cmdRepo.QueueRetention(ctx, old, versions, commands)
	if err != nil {
		return false, err
	}
	for _, id := range pending {
		item, ok := local[id]
		if !ok {
			return false, errors.New("清理计划中的本机副本已变更")
		}
		if err := item.provider.Delete(ctx, item.StoragePath); err != nil {
			return false, err
		}
		done, err = s.cmdRepo.ConfirmLocalRemoval(ctx, old.ID, old.NodeID, id)
		if err != nil {
			return false, err
		}
	}
	return done, nil
}

func logRetention(log *backup.ExecutionLogger, result *retention.CleanupResult, err error) {
	if err != nil {
		log.Warnf("执行保留策略失败，请检查历史备份与存储连接")
		return
	}
	if result.DeletedRecords > 0 || result.DeletedObjects > 0 {
		log.Infof("保留策略已清理 %d 条记录、%d 个存储对象", result.DeletedRecords, result.DeletedObjects)
	}
	if result.PendingRecords > 0 {
		log.Infof("保留策略有 %d 条记录等待远端删除回执", result.PendingRecords)
	}
	if len(result.Warnings) > 0 {
		log.Warnf("保留策略有 %d 条警告，请核对历史备份的存储位置与权限", len(result.Warnings))
	}
}

// 本机和 Agent 共用告警阈值、通知字段和脱敏后的收尾日志。
func (s *BackupExecutionService) notifyAndLog(ctx context.Context, task *model.BackupTask, record *model.BackupRecord, log *backup.ExecutionLogger, persisted bool) {
	notifyCtx, cancel := finalizationContext(ctx)
	if !persisted || s.shouldNotify(notifyCtx, task, record) {
		notice := model.BackupRecord{
			ID: record.ID, TaskID: task.ID, Status: record.Status, FileName: record.FileName, FileSize: record.FileSize,
			StoragePath: record.StoragePath, ErrorMessage: record.ErrorMessage, StartedAt: record.StartedAt,
			CompletedAt: record.CompletedAt, DurationSeconds: record.DurationSeconds,
		}
		if err := s.notifier.NotifyBackupResult(notifyCtx, BackupExecutionNotification{Task: task, Record: &notice, Error: buildOptionalError(record.ErrorMessage)}); err != nil {
			log.Warnf("发送备份通知失败，请检查通知渠道的连接与凭据")
		}
	} else {
		log.Infof("连续失败次数未达通知阈值（%d），跳过本次告警", task.AlertOnConsecutiveFails)
	}
	cancel()
	if lines := log.String(); persisted && lines != "" {
		logCtx, stop := finalizationContext(ctx)
		defer stop()
		if err := s.records.AppendCompletionLog(logCtx, record.ID, lines); err != nil {
			s.logger.Warn("追加备份收尾日志失败", zap.Uint("record_id", record.ID), zap.Error(err))
		}
	}
}
