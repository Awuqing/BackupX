package service

import (
	"context"
	"fmt"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type TaskRemovalPreview struct {
	ID        uint     `json:"id"`
	Name      string   `json:"name"`
	Revision  string   `json:"revision"`
	BlockedBy []string `json:"blockedBy,omitempty"`
	repository.TaskRemovalStats
}

func removalRevision(task *model.BackupTask, stats repository.TaskRemovalStats) string {
	return fmt.Sprintf("%d.%d.%d.%d.%d.%d.%d.%d", task.ID, task.UpdatedAt.UnixNano(), stats.RecordCount,
		stats.LatestID, stats.LockedCount, stats.RunningCount, stats.TotalSize, stats.SharedCount)
}

// PreviewRemoval 只读取数据库。已选下游排在上游之前，未选下游阻止删除它依赖的任务。
func (s *BackupTaskService) PreviewRemoval(ctx context.Context, ids []uint) ([]TaskRemovalPreview, error) {
	tasks, err := s.tasks.List(ctx, repository.BackupTaskListOptions{DependenciesOnly: true})
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_LOOKUP_FAILED", "无法检查关联任务", err)
	}
	byID := make(map[uint]*model.BackupTask, len(tasks))
	dependents := make(map[uint][]uint)
	for i := range tasks {
		task := &tasks[i]
		byID[task.ID] = task
		for _, upstream := range model.ParseTaskIDs(task.DependsOnTaskIDs) {
			dependents[upstream] = append(dependents[upstream], task.ID)
		}
	}
	selected := make(map[uint]bool, len(ids))
	for _, id := range ids {
		if id == 0 || selected[id] {
			return nil, apperror.BadRequest("BACKUP_TASK_BATCH_INVALID", "任务编号无效或重复", nil)
		}
		if byID[id] == nil {
			return nil, apperror.Conflict("BACKUP_TASK_CHANGED", fmt.Sprintf("任务 #%d 已不存在，请刷新任务列表", id), nil)
		}
		selected[id] = true
	}
	stats, err := s.tasks.RemovalStats(ctx, ids)
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_LIST_FAILED", "无法统计备份历史", err)
	}
	items := make([]TaskRemovalPreview, 0, len(ids))
	visiting, done := make(map[uint]bool), make(map[uint]bool)
	var visit func(uint) error
	visit = func(id uint) error {
		if done[id] {
			return nil
		}
		if visiting[id] {
			return apperror.Conflict("BACKUP_TASK_HAS_DEPENDENTS", "任务依赖存在循环，请先解除关联", nil)
		}
		visiting[id] = true
		task := byID[id]
		item := TaskRemovalPreview{ID: id, Name: task.Name, TaskRemovalStats: stats[id], Revision: removalRevision(task, stats[id])}
		for _, child := range dependents[id] {
			if !selected[child] {
				item.BlockedBy = append(item.BlockedBy, byID[child].Name)
			} else if err := visit(child); err != nil {
				return err
			}
		}
		items = append(items, item)
		done[id] = true
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return items, nil
}
