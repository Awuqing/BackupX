package service

import (
	"context"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
)

type TaskScheduleUpdate struct {
	TaskID   uint   `json:"taskId"`
	Kind     string `json:"kind"`
	CronExpr string `json:"cronExpr"`
	TaskName string `json:"-"`
	Changed  bool   `json:"-"`
}

// UpdateSchedule 仅调整已启用的现有规则。草稿不能开启任务或新增调度。
func (s *BackupTaskService) UpdateSchedule(ctx context.Context, id uint, kind, expr string, updatedAt time.Time) (*TaskScheduleUpdate, error) {
	if id == 0 || uint64(id) > math.MaxInt64 || updatedAt.IsZero() || (kind != "backup" && kind != "verify") ||
		strings.TrimSpace(expr) == "" || utf8.RuneCountInString(expr) > 64 {
		return nil, apperror.BadRequest("BACKUP_TASK_INVALID", "请检查任务编号、版本、计划类型及 Cron 表达式", nil)
	}
	expr = strings.TrimSpace(expr)
	release, err := acquireTaskUse(s.tasks, id)
	if err != nil {
		return nil, err
	}
	defer release()
	s.scheduleMu.Lock()
	defer s.scheduleMu.Unlock()
	item, err := s.tasks.FindTaskSchedule(ctx, id, kind)
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_GET_FAILED", "无法读取任务计划", err)
	}
	if item == nil {
		return nil, apperror.New(http.StatusNotFound, "BACKUP_TASK_NOT_FOUND", "备份任务不存在", nil)
	}
	changed := apperror.Conflict("BACKUP_TASK_CHANGED", "任务或定时计划已更改，请刷新日历后重新试排", nil)
	if !item.Enabled || !item.UpdatedAt.Equal(updatedAt) {
		return nil, changed
	}
	draft := *item
	previous, windows := item.CronExpr, item.MaintenanceWindows
	if kind == "verify" {
		if !item.VerifyEnabled || strings.TrimSpace(item.VerifyCronExpr) == "" {
			return nil, changed
		}
		taskType := normalizeBackupTaskType(item.Type)
		pitr := taskType == model.BackupTaskTypeMySQL && backup.MySQLPITREnabled(item.ExtraConfig)
		if err := validateVerificationMode(taskType, normalizeVerifyMode(item.VerifyMode), pitr); err != nil {
			return nil, err
		}
		previous, windows = item.VerifyCronExpr, ""
		draft.VerifyCronExpr = expr
	} else {
		if strings.TrimSpace(item.CronExpr) == "" {
			return nil, changed
		}
		draft.CronExpr = expr
	}
	if _, err := scheduleTriggers(expr, windows, time.Now(), 1, ""); err != nil {
		return nil, err
	}
	result := &TaskScheduleUpdate{TaskID: id, Kind: kind, CronExpr: expr, TaskName: item.Name}
	if expr == strings.TrimSpace(previous) {
		return result, nil
	}
	var apply func()
	if s.scheduler != nil {
		apply, err = s.scheduler.PrepareTaskRule(&draft, kind)
		if err != nil {
			return nil, apperror.Internal("BACKUP_TASK_SCHEDULE_FAILED", "调度准备失败，已保留原计划", err)
		}
	}
	ok, err := s.tasks.UpdateTaskSchedule(ctx, item, kind, expr)
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_UPDATE_FAILED", "无法保存任务计划", err)
	}
	if !ok {
		return nil, changed
	}
	// 提交后即使请求取消，也要完成本机内存中的条目替换。
	if apply != nil {
		apply()
	}
	result.Changed = true
	return result, nil
}
