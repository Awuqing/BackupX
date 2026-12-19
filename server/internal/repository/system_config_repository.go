package repository

import (
	"context"
	"errors"

	"backupx/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SystemConfigRepository interface {
	GetByKey(context.Context, string) (*model.SystemConfig, error)
	ListByKeys(context.Context, []string) ([]model.SystemConfig, error)
	Upsert(context.Context, *model.SystemConfig) error
}

type GormSystemConfigRepository struct {
	db *gorm.DB
}

func NewSystemConfigRepository(db *gorm.DB) *GormSystemConfigRepository {
	return &GormSystemConfigRepository{db: db}
}

func (r *GormSystemConfigRepository) GetByKey(ctx context.Context, key string) (*model.SystemConfig, error) {
	var item model.SystemConfig
	if err := r.db.WithContext(ctx).Where("key = ?", key).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormSystemConfigRepository) ListByKeys(ctx context.Context, keys []string) ([]model.SystemConfig, error) {
	var items []model.SystemConfig
	if len(keys) == 0 {
		return items, nil
	}
	if err := r.db.WithContext(ctx).Where("key IN ?", keys).Order("key ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func systemConfigConflict() clause.OnConflict {
	return clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "encrypted", "updated_at"}),
	}
}

func (r *GormSystemConfigRepository) Upsert(ctx context.Context, item *model.SystemConfig) error {
	return r.db.WithContext(ctx).Clauses(systemConfigConflict()).Create(item).Error
}

// UpsertMany 用同一条语句写入关联的配置项，避免地址和凭据只更新一半。
func (r *GormSystemConfigRepository) UpsertMany(ctx context.Context, items []model.SystemConfig) error {
	if len(items) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Clauses(systemConfigConflict()).Create(&items).Error
}
