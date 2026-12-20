package repository

import (
	"context"
	"errors"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type NotificationRepository interface {
	List(context.Context) ([]model.Notification, error)
	ListEnabledForEvent(context.Context, bool) ([]model.Notification, error)
	FindByID(context.Context, uint) (*model.Notification, error)
	FindByName(context.Context, string) (*model.Notification, error)
	FindLoginOTP(context.Context, string) (*model.Notification, error)
	Create(context.Context, *model.Notification) error
	Update(context.Context, *model.Notification) error
	Delete(context.Context, uint) error
	SetLoginOTP(context.Context, *model.Notification, uint, bool) error
}

type GormNotificationRepository struct {
	db *gorm.DB
}

func NewNotificationRepository(db *gorm.DB) *GormNotificationRepository {
	return &GormNotificationRepository{db: db}
}

func (r *GormNotificationRepository) List(ctx context.Context) ([]model.Notification, error) {
	var items []model.Notification
	if err := r.db.WithContext(ctx).Order("updated_at desc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormNotificationRepository) ListEnabledForEvent(ctx context.Context, success bool) ([]model.Notification, error) {
	query := r.db.WithContext(ctx).Model(&model.Notification{}).Where("enabled = ?", true)
	if success {
		query = query.Where("on_success = ?", true)
	} else {
		query = query.Where("on_failure = ?", true)
	}
	var items []model.Notification
	if err := query.Order("updated_at desc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormNotificationRepository) FindByID(ctx context.Context, id uint) (*model.Notification, error) {
	var item model.Notification
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormNotificationRepository) FindByName(ctx context.Context, name string) (*model.Notification, error) {
	var item model.Notification
	if err := r.db.WithContext(ctx).Where("name = ?", name).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormNotificationRepository) Create(ctx context.Context, item *model.Notification) error {
	item.LoginOTP = false
	// 两个字段的数据库默认值均为 true。显式关闭时避免 GORM 在插入时将其改回默认值。
	enabled, failure := item.Enabled, item.OnFailure
	if enabled && failure {
		return r.db.WithContext(ctx).Create(item).Error
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		item.Enabled, item.OnFailure = enabled, failure
		return tx.Model(item).UpdateColumns(map[string]any{"enabled": enabled, "on_failure": failure}).Error
	})
}

func (r *GormNotificationRepository) Update(ctx context.Context, item *model.Notification) error {
	result := r.db.WithContext(ctx).Model(item).Where("login_otp = ?", false).
		Select("*").Omit("ID", "CreatedAt", "LoginOTP").Updates(item)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *GormNotificationRepository) Delete(ctx context.Context, id uint) error {
	result := r.db.WithContext(ctx).Where("login_otp = ?", false).Delete(&model.Notification{}, id)
	if result.Error == nil && result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}
