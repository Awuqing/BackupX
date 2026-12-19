package repository

import (
	"context"
	"errors"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

// RestoreRecordListOptions 恢复记录列表筛选条件。
type RestoreRecordListOptions struct {
	TaskID         *uint
	BackupRecordID *uint
	NodeID         *uint
	Status         string
	DateFrom       *time.Time
	DateTo         *time.Time
	Limit          int
	Offset         int
}

// RestoreRecordRepository 恢复记录仓储接口。
type RestoreRecordRepository interface {
	Create(ctx context.Context, item *model.RestoreRecord) error
	Update(ctx context.Context, item *model.RestoreRecord) error
	UpdateRunning(ctx context.Context, item *model.RestoreRecord, logAppend string) (bool, error)
	Delete(ctx context.Context, id uint) error
	FindByID(ctx context.Context, id uint) (*model.RestoreRecord, error)
	CountByStatus(ctx context.Context, options RestoreRecordListOptions) (map[string]int64, error)
	List(ctx context.Context, options RestoreRecordListOptions) ([]model.RestoreRecord, error)
	Count(ctx context.Context) (int64, error)
}

type GormRestoreRecordRepository struct {
	db *gorm.DB
}

func NewRestoreRecordRepository(db *gorm.DB) *GormRestoreRecordRepository {
	return &GormRestoreRecordRepository{db: db}
}

func (r *GormRestoreRecordRepository) Create(ctx context.Context, item *model.RestoreRecord) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *GormRestoreRecordRepository) Update(ctx context.Context, item *model.RestoreRecord) error {
	return updateOperationResult(r.db.WithContext(ctx), item.ID, item, "LogContent")
}

// UpdateRunning 仅更新执行字段。超时和节点回报竞争时只允许首个终态落库，
// 增量日志在同一条 SQL 中追加到最新文本，不用读出的旧值覆盖并发写入。
func (r *GormRestoreRecordRepository) UpdateRunning(ctx context.Context, item *model.RestoreRecord, logAppend string) (bool, error) {
	fields := map[string]any{
		"status":           item.Status,
		"completed_at":     item.CompletedAt,
		"duration_seconds": item.DurationSeconds,
		"error_message":    item.ErrorMessage,
	}
	if logAppend != "" {
		fields["log_content"] = gorm.Expr(`CASE
			WHEN COALESCE(log_content, '') = '' THEN ?
			WHEN substr(log_content,-1) = char(10) THEN log_content || ?
			ELSE log_content || char(10) || ?
		END`, logAppend, logAppend, logAppend)
	}
	result := r.db.WithContext(ctx).Model(&model.RestoreRecord{}).
		Where("id = ? AND status = ?", item.ID, model.RestoreRecordStatusRunning).Updates(fields)
	return result.RowsAffected > 0, result.Error
}

func (r *GormRestoreRecordRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&model.RestoreRecord{}, id).Error
}

func (r *GormRestoreRecordRepository) FindByID(ctx context.Context, id uint) (*model.RestoreRecord, error) {
	var item model.RestoreRecord
	if err := r.db.WithContext(ctx).
		Preload("Task").
		Preload("BackupRecord").
		First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormRestoreRecordRepository) filteredRecords(ctx context.Context, options RestoreRecordListOptions) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&model.RestoreRecord{})
	if options.NodeID != nil {
		query = query.Where("node_id = ?", *options.NodeID)
	}
	return filterOperationRecords(query, options.TaskID, options.BackupRecordID, options.Status, options.DateFrom, options.DateTo)
}

func (r *GormRestoreRecordRepository) CountByStatus(ctx context.Context, options RestoreRecordListOptions) (map[string]int64, error) {
	return countRecordStatuses(r.filteredRecords(ctx, options))
}

func (r *GormRestoreRecordRepository) List(ctx context.Context, options RestoreRecordListOptions) ([]model.RestoreRecord, error) {
	query := r.filteredRecords(ctx, options).
		Omit("LogContent").
		Preload("Task", selectRecordName).
		Preload("BackupRecord", selectBackupFile).
		Order("started_at desc, id desc")
	if options.Limit > 0 {
		query = query.Limit(options.Limit)
	}
	if options.Offset > 0 {
		query = query.Offset(options.Offset)
	}
	var items []model.RestoreRecord
	if err := query.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormRestoreRecordRepository) Count(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.RestoreRecord{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}
