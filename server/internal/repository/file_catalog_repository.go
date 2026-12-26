package repository

import (
	"context"
	"errors"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type FileCatalogRepository interface {
	ListFilePoints(ctx context.Context, taskID, beforeID uint, limit int) ([]FilePoint, error)
	FindManifest(ctx context.Context, id uint) (*model.BackupRecord, error)
}

type FilePoint struct {
	ID           uint      `json:"id"`
	TaskID       uint      `json:"taskId"`
	NodeID       uint      `json:"nodeId"`
	StartedAt    time.Time `json:"startedAt"`
	BackupKind   string    `json:"backupKind"`
	BaseRecordID uint      `json:"baseRecordId,omitempty"`
	FileSize     int64     `json:"fileSize"`
	Locked       bool      `json:"locked"`
	HasManifest  bool      `json:"hasManifest"`
}

// ListFilePoints 使用创建记录的递增 ID 作为游标。翻页期间有新备份或保留策略清理旧记录，
// 也不会把相邻页整体错开。仅查询清单是否存在，旧记录保留在时间线上以标示覆盖缺口。
func (r *GormBackupRecordRepository) ListFilePoints(ctx context.Context, taskID, beforeID uint, limit int) ([]FilePoint, error) {
	query := r.db.WithContext(ctx).Model(&model.BackupRecord{}).
		Select("id, task_id, node_id, started_at, backup_kind, base_record_id, file_size, locked, (manifest IS NOT NULL AND manifest <> '') AS has_manifest").
		Where("task_id = ? AND status = ? AND backup_kind IN ? AND storage_path <> ''", taskID, model.BackupRecordStatusSuccess,
			[]string{model.BackupKindFull, model.BackupKindDifferential, model.BackupKindRepository})
	if beforeID != 0 {
		query = query.Where("id < ?", beforeID)
	}
	var items []FilePoint
	if err := query.Order("id DESC").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// FindManifest 不加载日志、任务配置、存储凭据或副本详情，保留核对历史来源和全量基线所需字段。
func (r *GormBackupRecordRepository) FindManifest(ctx context.Context, id uint) (*model.BackupRecord, error) {
	var item model.BackupRecord
	err := r.db.WithContext(ctx).Select("id", "task_id", "node_id", "started_at", "status", "backup_kind", "base_record_id",
		"file_name", "file_size", "locked", "storage_path", "source_snapshot", "manifest").First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}
