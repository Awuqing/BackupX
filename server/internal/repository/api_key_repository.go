package repository

import (
	"context"
	"errors"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type ApiKeyRepository interface {
	Create(ctx context.Context, key *model.ApiKey) error
	Update(ctx context.Context, key *model.ApiKey) error
	Delete(ctx context.Context, id uint) error
	FindByID(ctx context.Context, id uint) (*model.ApiKey, error)
	FindByHash(ctx context.Context, hash string) (*model.ApiKey, error)
	List(ctx context.Context) ([]model.ApiKey, error)
	MarkUsed(ctx context.Context, id uint, at time.Time) error
}

type GormApiKeyRepository struct {
	db *gorm.DB
}

func NewApiKeyRepository(db *gorm.DB) *GormApiKeyRepository {
	return &GormApiKeyRepository{db: db}
}

func (r *GormApiKeyRepository) Create(ctx context.Context, key *model.ApiKey) error {
	return r.db.WithContext(ctx).Create(key).Error
}

func (r *GormApiKeyRepository) Update(ctx context.Context, key *model.ApiKey) error {
	// 不回写并发认证更新的最近使用时间，撤销后的旧编辑也不能新增凭据。
	result := r.db.WithContext(ctx).Model(key).Select("Disabled", "ExpiresAt").Updates(key)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *GormApiKeyRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&model.ApiKey{}, id).Error
}

func (r *GormApiKeyRepository) FindByID(ctx context.Context, id uint) (*model.ApiKey, error) {
	var item model.ApiKey
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormApiKeyRepository) FindByHash(ctx context.Context, hash string) (*model.ApiKey, error) {
	var item model.ApiKey
	if err := r.db.WithContext(ctx).Where("key_hash = ?", hash).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormApiKeyRepository) List(ctx context.Context) ([]model.ApiKey, error) {
	var items []model.ApiKey
	if err := r.db.WithContext(ctx).Omit("KeyHash").Order("created_at desc, id desc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// MarkUsed 更新最近使用时间。并发调用不能让时间倒退。
func (r *GormApiKeyRepository) MarkUsed(ctx context.Context, id uint, at time.Time) error {
	return r.db.WithContext(ctx).
		Model(&model.ApiKey{}).
		Where("id = ? AND (last_used_at IS NULL OR last_used_at < ?)", id, at).
		UpdateColumn("last_used_at", at).Error
}
