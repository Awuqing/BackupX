package service

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/storage/codec"
)

// 地址也可能携带访问令牌，两个字段都只供内部投递使用。
type auditWebhookConfig struct {
	url, secret string
}

func (s *SettingsService) webhookItems(ctx context.Context) ([]model.SystemConfig, error) {
	items, err := s.configs.ListByKeys(ctx, []string{SettingKeyAuditWebhookURL, SettingKeyAuditWebhookSecret})
	if err != nil {
		return nil, apperror.Internal("SETTINGS_WEBHOOK_FAILED", "无法加载审计推送配置", err)
	}
	return items, nil
}

func (s *SettingsService) decodeWebhook(items []model.SystemConfig) (*auditWebhookConfig, error) {
	hook := &auditWebhookConfig{}
	for _, item := range items {
		// 旧版明文配置仅在管理员下次保存时转换。
		value := item.Value
		if item.Encrypted {
			if err := s.cipher.DecryptJSON(item.Value, &value); err != nil {
				return nil, apperror.Internal("SETTINGS_WEBHOOK_DECRYPT_FAILED", "无法解密审计推送配置", err)
			}
		}
		switch item.Key {
		case SettingKeyAuditWebhookURL:
			hook.url = strings.TrimSpace(value)
		case SettingKeyAuditWebhookSecret:
			hook.secret = strings.TrimSpace(value)
		}
	}
	return hook, nil
}

func validAuditEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(raw, " \t\r\n#\\") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n > 0
	}
	return true
}

func (s *SettingsService) mergeWebhook(items []model.SystemConfig, settings map[string]string) (*auditWebhookConfig, error) {
	endpoint, hasURL := settings[SettingKeyAuditWebhookURL]
	secret, hasSecret := settings[SettingKeyAuditWebhookSecret]
	next := &auditWebhookConfig{url: strings.TrimSpace(endpoint), secret: strings.TrimSpace(secret)}
	if hasURL && next.url == "" {
		if next.secret != "" {
			return nil, apperror.BadRequest("SETTINGS_WEBHOOK_DISABLED", "停用时不能指定签名密钥", nil)
		}
		return next, nil
	}
	if !hasURL || !hasSecret {
		current, err := s.decodeWebhook(items)
		if err != nil {
			return nil, err
		}
		if !hasURL {
			next.url = current.url
		}
		if !hasSecret {
			if next.url != current.url && current.secret != "" {
				return nil, apperror.BadRequest("SETTINGS_WEBHOOK_SECRET_REQUIRED", "更换接收地址时须重新指定签名密钥或明确清空", nil)
			}
			next.secret = current.secret
		}
	}
	if !validAuditEndpoint(next.url) {
		return nil, apperror.BadRequest("SETTINGS_WEBHOOK_URL_INVALID", "请输入有效的 HTTP 或 HTTPS 地址，不含用户信息或片段", nil)
	}
	if codec.IsMaskedString(next.secret) {
		return nil, apperror.BadRequest("SETTINGS_WEBHOOK_SECRET_INVALID", "请重新输入签名密钥", nil)
	}
	return next, nil
}

func (s *SettingsService) encodeWebhook(hook *auditWebhookConfig) ([]model.SystemConfig, error) {
	items := []model.SystemConfig{{Key: SettingKeyAuditWebhookURL, Value: hook.url}, {Key: SettingKeyAuditWebhookSecret, Value: hook.secret}}
	for i := range items {
		if items[i].Value == "" {
			continue
		}
		value, err := s.cipher.EncryptJSON(items[i].Value)
		if err != nil {
			return nil, apperror.Internal("SETTINGS_WEBHOOK_ENCRYPT_FAILED", "无法加密审计推送配置", err)
		}
		items[i].Value, items[i].Encrypted = value, true
	}
	return items, nil
}
