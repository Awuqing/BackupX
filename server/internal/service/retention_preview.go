package service

import (
	"context"
	"net/http"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup/retention"
)

type RetentionPreviewInput struct {
	RetentionDays int `json:"retentionDays" binding:"min=0"`
	MaxBackups    int `json:"maxBackups" binding:"min=0"`
	KeepDaily     int `json:"keepDaily" binding:"min=0"`
	KeepWeekly    int `json:"keepWeekly" binding:"min=0"`
	KeepMonthly   int `json:"keepMonthly" binding:"min=0"`
	KeepYearly    int `json:"keepYearly" binding:"min=0"`
}

func (s *BackupTaskService) PreviewRetention(ctx context.Context, id uint, input RetentionPreviewInput) (*retention.Preview, error) {
	task, err := s.tasks.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_GET_FAILED", "无法获取备份任务详情", err)
	}
	if task == nil {
		return nil, apperror.New(http.StatusNotFound, "BACKUP_TASK_NOT_FOUND", "备份任务不存在", nil)
	}
	if s.execution == nil || s.execution.retention == nil {
		return nil, apperror.Internal("RETENTION_UNAVAILABLE", "当前实例未启用备份保留服务", nil)
	}
	task.RetentionDays, task.MaxBackups = input.RetentionDays, input.MaxBackups
	task.KeepDaily, task.KeepWeekly = input.KeepDaily, input.KeepWeekly
	task.KeepMonthly, task.KeepYearly = input.KeepMonthly, input.KeepYearly
	result, err := s.execution.retention.Preview(ctx, task)
	if err != nil {
		return nil, apperror.Internal("RETENTION_PREVIEW_FAILED", "无法获取保留策略试算结果", err)
	}
	return &result, nil
}
