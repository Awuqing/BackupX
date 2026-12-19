package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"

	"backupx/server/internal/notify"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type LoginOTPChannelInput struct {
	Enabled           *bool     `json:"enabled" binding:"required"`
	PreviousID        *uint     `json:"previousId" binding:"required"`
	ExpectedUpdatedAt time.Time `json:"expectedUpdatedAt" binding:"required"`
	Endpoint          string    `json:"endpoint" binding:"max=4096"`
}

func loginOTPChanged() error {
	return apperror.Conflict("NOTIFICATION_OTP_CHANGED", "登录投递渠道已变更，请刷新后重新确认", nil)
}

func protectedOTPChannel() error {
	return apperror.Conflict("NOTIFICATION_OTP_PROTECTED", "该渠道用于登录验证，请先指定其他渠道或解除绑定", nil)
}

// 涉及验证码投递时需要管理员重新确认实际端点，避免根据可编辑的显示名称误选告警渠道。
func (s *NotificationService) SetLoginOTP(ctx context.Context, id uint, input LoginOTPChannelInput) error {
	if input.Enabled == nil || input.PreviousID == nil || input.ExpectedUpdatedAt.IsZero() {
		return apperror.BadRequest("NOTIFICATION_OTP_INVALID", "缺少渠道版本或当前绑定信息", nil)
	}
	item, err := s.notifications.FindByID(ctx, id)
	if err != nil {
		return apperror.Internal("NOTIFICATION_GET_FAILED", "无法读取通知渠道", err)
	}
	if item == nil || !item.UpdatedAt.Equal(input.ExpectedUpdatedAt) || item.LoginOTP == *input.Enabled {
		return loginOTPChanged()
	}
	if *input.Enabled {
		if !item.Enabled || (item.Type != "email" && item.Type != "webhook") {
			return apperror.BadRequest("NOTIFICATION_OTP_INVALID", "请先启用邮件或短信 Webhook 渠道", nil)
		}
		config, err := s.loginDeliveryConfig(item)
		if err != nil {
			return err
		}
		endpoint := strings.TrimSpace(fmt.Sprint(config["url"]))
		if item.Type == "email" {
			endpoint = net.JoinHostPort(strings.TrimSpace(fmt.Sprint(config["host"])), strings.TrimSpace(fmt.Sprint(config["port"])))
		}
		if strings.TrimSpace(input.Endpoint) != endpoint {
			return apperror.BadRequest("NOTIFICATION_OTP_ENDPOINT", "接收地址不匹配，请核对后重试", nil)
		}
	}
	err = s.notifications.SetLoginOTP(ctx, item, *input.PreviousID, *input.Enabled)
	switch {
	case errors.Is(err, repository.ErrLoginOTPInUse):
		return apperror.Conflict("NOTIFICATION_OTP_IN_USE", "仍有账号使用此方式登录，请直接指定其他渠道", nil)
	case errors.Is(err, repository.ErrLoginOTPChanged):
		return loginOTPChanged()
	case err != nil:
		return apperror.Internal("NOTIFICATION_OTP_FAILED", "更新登录投递渠道失败", err)
	default:
		return nil
	}
}

func (s *NotificationService) loginDeliveryConfig(item *model.Notification) (map[string]any, error) {
	config := map[string]any{}
	if err := s.cipher.DecryptJSON(item.ConfigCiphertext, &config); err != nil {
		return nil, apperror.Internal("NOTIFICATION_DECRYPT_FAILED", "无法读取登录投递配置", err)
	}
	if err := s.registry.Validate(item.Type, config); err != nil {
		return nil, apperror.BadRequest("NOTIFICATION_OTP_INVALID", "请检查登录投递配置", err)
	}
	if item.Type == "webhook" {
		raw, _ := config["url"].(string)
		endpoint, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" {
			return nil, apperror.BadRequest("NOTIFICATION_OTP_HTTPS", "短信投递需要不含用户信息和片段的 HTTPS 地址", nil)
		}
	}
	return config, nil
}

// SMTP 告警允许逗号分隔多个地址，登录验证码只允许发送给账号本人的单一地址。
func validOTPEmail(value string) bool {
	value = strings.TrimSpace(value)
	addr, err := mail.ParseAddress(value)
	return err == nil && addr.Address == value && !strings.ContainsAny(value, ",;\r\n")
}

func validOTPPhone(value string) bool {
	return strings.TrimSpace(value) != "" && !strings.ContainsAny(value, ",;\r\n")
}

func (s *NotificationService) loginOTPConfig(ctx context.Context, kind string) (map[string]any, error) {
	items, err := s.notifications.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range items {
		item := &items[i]
		if item.LoginOTP && item.Enabled && item.Type == kind {
			return s.loginDeliveryConfig(item)
		}
	}
	return nil, fmt.Errorf("no login channel assigned for %s", kind)
}

func (s *NotificationService) sendLoginOTP(ctx context.Context, kind string, override map[string]any, message notify.Message) error {
	config, err := s.loginOTPConfig(ctx, kind)
	if err != nil {
		return err
	}
	for k, v := range override {
		config[k] = v
	}
	return s.registry.Send(ctx, kind, config, message)
}
