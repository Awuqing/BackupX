package repository

import (
	"context"
	"errors"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

var (
	ErrLoginOTPChanged = errors.New("login notification changed")
	ErrLoginOTPInUse   = errors.New("login notification in use")
)

func (r *GormNotificationRepository) FindLoginOTP(ctx context.Context, kind string) (*model.Notification, error) {
	var item model.Notification
	err := r.db.WithContext(ctx).Where("type = ? AND enabled = 1 AND login_otp = 1", kind).Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// SetLoginOTP 在同一事务切换指定渠道。普通编辑、删除不能改动已指定渠道，
// 调用方必须提供查看时的渠道 ID 和目标版本，避免基于过期页面替换接收方。
func (r *GormNotificationRepository) SetLoginOTP(ctx context.Context, item *model.Notification, previousID uint, enabled bool) error {
	var accountField string
	switch item.Type {
	case "webhook":
		accountField = "sms_otp_enabled"
	case "email":
		accountField = "email_otp_enabled"
	default:
		return ErrLoginOTPChanged
	}
	if item.ID == 0 || item.UpdatedAt.IsZero() || (!enabled && previousID != item.ID) {
		return ErrLoginOTPChanged
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if enabled && previousID != 0 {
			// 先释放旧渠道。新渠道失效时事务回滚，旧渠道继续有效。
			previous := tx.Model(&model.Notification{}).Where("id = ? AND type = ? AND login_otp = ?", previousID, item.Type, true).Update("login_otp", false)
			if previous.Error != nil {
				return previous.Error
			}
			if previous.RowsAffected != 1 {
				return ErrLoginOTPChanged
			}
		}
		target := tx.Model(&model.Notification{}).Where("id = ? AND type = ? AND updated_at = ? AND login_otp = ?", item.ID, item.Type, item.UpdatedAt, !enabled)
		if enabled {
			target = target.Where("enabled = ? AND NOT EXISTS (SELECT 1 FROM notifications WHERE type = ? AND login_otp = ?)", true, item.Type, true)
		} else {
			// 即使账户暂时停用，也保留将来重新登录所需的渠道。
			target = target.Where("NOT EXISTS (SELECT 1 FROM users WHERE "+accountField+" = ?)", true)
		}
		result := target.Update("login_otp", enabled)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			if !enabled {
				var count int64
				if err := tx.Model(&model.User{}).Where(accountField+" = ?", true).Count(&count).Error; err != nil {
					return err
				}
				if count > 0 {
					return ErrLoginOTPInUse
				}
			}
			return ErrLoginOTPChanged
		}
		return nil
	})
}
