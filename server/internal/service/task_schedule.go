package service

import (
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
)

type SchedulePreviewInput struct {
	CronExpr           string `json:"cronExpr" binding:"max=64"`
	MaintenanceWindows string `json:"maintenanceWindows" binding:"max=500"`
}

type ScheduledTrigger struct {
	At            time.Time `json:"at"`
	OutsideWindow bool      `json:"outsideWindow"`
}

// PreviewTaskSchedule 从当前服务器时间估算，不保存任务、不向调度器注册条目。
func PreviewTaskSchedule(input SchedulePreviewInput) ([]ScheduledTrigger, error) {
	return scheduleTriggers(input.CronExpr, input.MaintenanceWindows, time.Now(), 5, "")
}

func validateTaskSchedule(expr string, verify bool, verifyExpr string, windows string) error {
	now := time.Now()
	if _, err := scheduleTriggers(expr, windows, now, 1, "备份"); err != nil {
		return err
	}
	if !verify {
		return nil
	}
	if strings.TrimSpace(verifyExpr) == "" {
		return apperror.BadRequest("BACKUP_TASK_INVALID", "启用验证演练时必须填写验证 Cron 表达式", nil)
	}
	// 验证任务有独立的计划，不受备份维护窗口限制。
	_, err := scheduleTriggers(verifyExpr, "", now, 1, "验证")
	return err
}

// scheduleTriggers 只计算理论触发点。窗口判断使用 Master 时区，与调度器保持一致。
func scheduleTriggers(expr, windows string, now time.Time, count int, kind string) ([]ScheduledTrigger, error) {
	if err := backup.ValidateMaintenanceWindows(windows); err != nil {
		return nil, apperror.BadRequest("BACKUP_TASK_INVALID", err.Error(), err)
	}
	triggers := make([]ScheduledTrigger, 0, count)
	if strings.TrimSpace(expr) == "" {
		return triggers, nil
	}
	parser := backup.TaskCronParser{}
	schedule, err := parser.Parse(expr)
	if err != nil {
		return nil, apperror.BadRequest("BACKUP_TASK_INVALID", kind+" Cron 表达式无效，请检查时间范围、字段数量或时区", err)
	}
	parsed := backup.ParseMaintenanceWindows(windows)
	for range count {
		next := schedule.Next(now)
		if next.IsZero() {
			if len(triggers) > 0 {
				break
			}
			return nil, apperror.BadRequest("BACKUP_TASK_INVALID", kind+" Cron 未找到可触发的日期，请检查月份与日期组合", nil)
		}
		next = next.In(now.Location())
		triggers = append(triggers, ScheduledTrigger{At: next, OutsideWindow: !backup.IsWithinWindow(next, parsed)})
		now = next
	}
	return triggers, nil
}
