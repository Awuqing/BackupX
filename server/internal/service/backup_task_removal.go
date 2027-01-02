package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup/retention"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
)

// DeleteResult 描述任务删除的结果信息，用于审计日志。
type DeleteResult struct {
	TaskName     string
	RecordCount  int
	CleanedFiles int
	QueuedFiles  int
}

func (s *BackupTaskService) Delete(ctx context.Context, id uint) (*DeleteResult, error) {
	return s.DeleteIfUnchanged(ctx, id, nil)
}

func (s *BackupTaskService) DeleteIfUnchanged(ctx context.Context, id uint, expected *string) (*DeleteResult, error) {
	release := s.tasks.TryRemove(id)
	if release == nil {
		return nil, apperror.Conflict("BACKUP_TASK_IN_USE", "该任务正在执行、修改或删除，请稍后重试", nil)
	}
	defer release()
	existing, err := s.tasks.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_GET_FAILED", "无法获取备份任务详情", err)
	}
	if existing == nil {
		return nil, apperror.New(http.StatusNotFound, "BACKUP_TASK_NOT_FOUND", "备份任务不存在", nil)
	}
	// 包括停用的下游任务，避免日后重新启用时依赖指向已经删除的任务。
	tasks, err := s.tasks.List(ctx, repository.BackupTaskListOptions{DependenciesOnly: true})
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_LOOKUP_FAILED", "无法检查关联任务", err)
	}
	for _, task := range tasks {
		for _, upstream := range model.ParseTaskIDs(task.DependsOnTaskIDs) {
			if upstream == id && task.ID != id {
				return nil, apperror.Conflict("BACKUP_TASK_HAS_DEPENDENTS", fmt.Sprintf("任务「%s」仍依赖当前任务，请先解除关联", task.Name), nil)
			}
		}
	}

	var plans []*recordRemoval
	if s.execution != nil {
		var unlock func()
		plans, unlock, err = s.execution.prepareTaskRemoval(ctx, id)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	if expected != nil {
		stats, err := s.tasks.RemovalStats(ctx, []uint{id})
		if err != nil {
			return nil, apperror.Internal("BACKUP_RECORD_LIST_FAILED", "无法复查备份历史", err)
		}
		if *expected != removalRevision(existing, stats[id]) {
			return nil, apperror.Conflict("BACKUP_TASK_CHANGED", "任务配置或备份历史已变化，请重新预览后再删除", nil)
		}
	}
	restoreSchedule := func(cause error) error {
		if s.scheduler == nil {
			return cause
		}
		rollbackCtx, cancel := finalizationContext(ctx)
		defer cancel()
		if err := s.scheduler.SyncTask(rollbackCtx, existing); err != nil {
			return apperror.Internal("BACKUP_TASK_SCHEDULE_FAILED", "清理未完成且调度恢复失败，请检查任务状态", errors.Join(cause, err))
		}
		return cause
	}
	if s.scheduler != nil {
		if err := s.scheduler.RemoveTask(ctx, id); err != nil {
			return nil, restoreSchedule(apperror.Internal("BACKUP_TASK_UNSCHEDULE_FAILED", "无法移除备份任务调度", err))
		}
	}

	result := &DeleteResult{TaskName: existing.Name}
	pending := 0
	waitingBases := make(map[uint]bool)
	for _, plan := range plans {
		// 同一批独立归档可一起派发，但有差异或 binlog 在等待回执时不能先删基线。
		if waitingBases[plan.record.ID] {
			continue
		}
		if err := s.execution.removePreparedRecord(ctx, plan); err != nil {
			if errors.Is(err, retention.ErrPending) {
				pending++
				if plan.record.BaseRecordID != 0 {
					waitingBases[plan.record.BaseRecordID] = true
				}
				continue
			}
			return nil, restoreSchedule(apperror.Internal("BACKUP_TASK_CLEANUP_FAILED",
				fmt.Sprintf("已清理 %d 条记录，备份 #%d 清理失败，任务已保留。%s", result.RecordCount, plan.record.ID, appErrorMessage(err)), err))
		}
		result.RecordCount++
		result.CleanedFiles += len(plan.objects)
	}
	if pending > 0 {
		return nil, restoreSchedule(apperror.Conflict("BACKUP_TASK_CLEANUP_PENDING",
			fmt.Sprintf("%d 条备份正在等待原节点确认删除，任务已保留。清理完成后请重新预览并删除任务", pending), nil))
	}
	if err := s.tasks.Delete(ctx, id); err != nil {
		return nil, restoreSchedule(apperror.Internal("BACKUP_TASK_DELETE_FAILED", fmt.Sprintf("已清理 %d 条记录，无法删除备份任务", result.RecordCount), err))
	}
	return result, nil
}

// 独占整组记录并检查锁、下载、运行状态及存储位置。任何一项不通过都不开始清理。
func (s *BackupExecutionService) prepareTaskRemoval(ctx context.Context, taskID uint) ([]*recordRemoval, func(), error) {
	records, err := s.records.ListByTask(ctx, taskID)
	if err != nil {
		return nil, nil, apperror.Internal("BACKUP_RECORD_LIST_FAILED", "无法检查备份历史", err)
	}
	// 先清理差异归档和 binlog，遇到存储故障时尚未清理的记录仍能找到基线。
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].BaseRecordID != 0 && records[j].BaseRecordID == 0
	})
	releases := make([]func(), 0, len(records))
	providers := make(map[uint]storage.StorageProvider)
	unlock := func() {
		for _, release := range releases {
			release()
		}
		// 校验或移除失败同样释放整批记录共用的客户端。
		s.closeProviders(ctx, providers)
	}
	ready := false
	defer func() {
		if !ready {
			unlock()
		}
	}()
	children := make(map[uint]int64)
	for i := range records {
		record := &records[i]
		if record.Locked {
			return nil, nil, apperror.Conflict("BACKUP_RECORD_LOCKED", fmt.Sprintf("备份 #%d 已保留锁定，无法删除任务", record.ID), nil)
		}
		if record.Status == model.BackupRecordStatusRunning {
			return nil, nil, apperror.Conflict("BACKUP_TASK_IN_USE", fmt.Sprintf("备份 #%d 正在执行，无法删除任务", record.ID), nil)
		}
		release := s.records.TryRemove(record.ID)
		if release == nil {
			return nil, nil, apperror.Conflict("BACKUP_RECORD_IN_USE", fmt.Sprintf("备份 #%d 正在使用或清理，无法删除任务", record.ID), nil)
		}
		releases = append(releases, release)
		if record.BaseRecordID != 0 && (record.Status == model.BackupRecordStatusSuccess || resumingRemoval(record)) && (record.BackupKind == model.BackupKindDifferential || record.BackupKind == model.BackupKindBinlog) {
			children[record.BaseRecordID]++
		}
	}

	if err := s.checkArchiveRemoval(ctx, records); err != nil {
		return nil, nil, err
	}
	plans := make([]*recordRemoval, 0, len(records))
	versions := make(map[uint]string)
	for i := range records {
		record := &records[i]
		allowed, err := s.records.CanRemove(ctx, record.ID)
		if err != nil {
			return nil, nil, apperror.Internal("BACKUP_RECORD_DELETE_FAILED", "无法复查备份使用状态", err)
		}
		if !allowed && !resumingRemoval(record) {
			return nil, nil, apperror.Conflict("BACKUP_RECORD_IN_USE", fmt.Sprintf("备份 #%d 已锁定、正在使用或状态已改变，请刷新后重试", record.ID), nil)
		}
		if record.BackupKind == model.BackupKindFull {
			count, err := s.records.CountDependentDifferentials(ctx, record.ID)
			if err != nil {
				return nil, nil, apperror.Internal("BACKUP_RECORD_DELETE_FAILED", "无法检查基线依赖", err)
			}
			if count != children[record.ID] {
				return nil, nil, apperror.Conflict("BACKUP_RECORD_HAS_DEPENDENTS", fmt.Sprintf("全量备份 #%d 存在其他依赖，已停止清理", record.ID), nil)
			}
		}
		plan, err := s.prepareRecordRemoval(ctx, record, providers)
		if err != nil {
			return nil, nil, err
		}
		// 同一批预检复用存储客户端，不能把旧客户端的结果记为新配置的回执。
		for _, item := range plan.objects {
			if version, ok := versions[item.StorageTargetID]; ok && version != item.version {
				return nil, nil, storageTargetChanged()
			}
			versions[item.StorageTargetID] = item.version
		}
		plans = append(plans, plan)
	}
	ready = true
	return plans, unlock, nil
}
