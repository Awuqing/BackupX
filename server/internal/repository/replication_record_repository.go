package repository

import (
	"context"
	"errors"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type ReplicationRecordListOptions struct {
	TaskID         *uint
	BackupRecordID *uint
	DestTargetID   *uint
	Status         string
	DateFrom       *time.Time
	DateTo         *time.Time
	Limit          int
	Offset         int
}

type ReplicationRecordRepository interface {
	Create(ctx context.Context, record *model.ReplicationRecord) error
	Update(ctx context.Context, record *model.ReplicationRecord) error
	FindByID(ctx context.Context, id uint) (*model.ReplicationRecord, error)
	CountByStatus(ctx context.Context, options ReplicationRecordListOptions) (map[string]int64, error)
	List(ctx context.Context, opts ReplicationRecordListOptions) ([]model.ReplicationRecord, error)
	Count(ctx context.Context) (int64, error)
}

type GormReplicationRecordRepository struct {
	db *gorm.DB
}

func NewReplicationRecordRepository(db *gorm.DB) *GormReplicationRecordRepository {
	return &GormReplicationRecordRepository{db: db}
}

func (r *GormReplicationRecordRepository) Create(ctx context.Context, item *model.ReplicationRecord) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *GormReplicationRecordRepository) Update(ctx context.Context, item *model.ReplicationRecord) error {
	return updateOperationResult(r.db.WithContext(ctx), item.ID, item, "Checksum", "FileSize")
}

func (r *GormReplicationRecordRepository) FindByID(ctx context.Context, id uint) (*model.ReplicationRecord, error) {
	var item model.ReplicationRecord
	if err := r.db.WithContext(ctx).
		Preload("BackupRecord").
		Preload("SourceTarget").
		Preload("DestTarget").
		First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormReplicationRecordRepository) filteredRecords(ctx context.Context, options ReplicationRecordListOptions) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&model.ReplicationRecord{})
	if options.DestTargetID != nil {
		query = query.Where("dest_target_id = ?", *options.DestTargetID)
	}
	return filterOperationRecords(query, options.TaskID, options.BackupRecordID, options.Status, options.DateFrom, options.DateTo)
}

func (r *GormReplicationRecordRepository) CountByStatus(ctx context.Context, options ReplicationRecordListOptions) (map[string]int64, error) {
	return countRecordStatuses(r.filteredRecords(ctx, options))
}

func (r *GormReplicationRecordRepository) List(ctx context.Context, options ReplicationRecordListOptions) ([]model.ReplicationRecord, error) {
	query := r.filteredRecords(ctx, options).
		Preload("SourceTarget", selectRecordName).
		Preload("DestTarget", selectRecordName).
		Order("started_at desc, id desc")
	if options.Limit > 0 {
		query = query.Limit(options.Limit)
	}
	if options.Offset > 0 {
		query = query.Offset(options.Offset)
	}
	var items []model.ReplicationRecord
	if err := query.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormReplicationRecordRepository) Count(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.ReplicationRecord{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// LatestForRestore 每个归档和目标只看最后一次复制。后续写入失败或尚未结束时，
// 不用更早的成功记录推断同一路径仍然完整。
func (r *GormReplicationRecordRepository) LatestForRestore(ctx context.Context, recordIDs []uint) ([]model.ReplicationRecord, error) {
	var rows []model.ReplicationRecord
	if len(recordIDs) == 0 {
		return rows, nil
	}
	db := r.db.WithContext(ctx)
	latest := db.Model(&model.ReplicationRecord{}).
		Select("MAX(id)").
		Where("backup_record_id IN ?", recordIDs).
		Group("backup_record_id, dest_target_id")
	err := db.Select("id", "task_id", "backup_record_id", "source_target_id", "dest_target_id", "storage_path", "file_size", "checksum", "status").
		Where("id IN (?) AND status = ?", latest, model.ReplicationStatusSuccess).
		Order("id").Find(&rows).Error
	return rows, err
}
