package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/storage/codec"
)

// AuditWebhookConfigurer 抽象审计 webhook 配置接口，由 AuditService 实现。
// 用接口解耦避免 settings_service 直接依赖 AuditService 具体类型。
type AuditWebhookConfigurer interface {
	SetWebhook(url, secret string)
}

type settingsStore interface {
	ListByKeys(context.Context, []string) ([]model.SystemConfig, error)
	UpsertMany(context.Context, []model.SystemConfig) error
}

type SettingsService struct {
	mu           sync.Mutex
	configs      settingsStore
	cipher       *codec.ConfigCipher
	auditWebhook AuditWebhookConfigurer
}

func NewSettingsService(configs settingsStore, cipher *codec.ConfigCipher) *SettingsService {
	return &SettingsService{configs: configs, cipher: cipher}
}

// SetAuditWebhookConfigurer 注入 audit webhook 配置接收方。
// 启动时立即用当前 DB 中的设置调用一次，后续每次 Update 变更 webhook key 时同步推送。
func (s *SettingsService) SetAuditWebhookConfigurer(ctx context.Context, configurer AuditWebhookConfigurer) error {
	if s == nil || configurer == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditWebhook = configurer
	items, err := s.webhookItems(ctx)
	if err != nil {
		return err
	}
	hook, err := s.decodeWebhook(items)
	if err != nil {
		return err
	}
	configurer.SetWebhook(hook.url, hook.secret)
	return nil
}

// 可被前端写入的系统设置键。新增键必须同步加入此清单，
// 否则 Update 会忽略（安全原则：显式 allow-list）。
const (
	SettingKeySiteName                  = "site_name"
	SettingKeyLanguage                  = "language"
	SettingKeyTimezone                  = "timezone"
	SettingKeyBackupNotificationEnabled = "backup_notification_enabled"
	SettingKeyBandwidthLimit            = "bandwidth_limit"
	SettingKeyAuditWebhookURL           = "audit_webhook_url"
	SettingKeyAuditWebhookSecret        = "audit_webhook_secret"
	// SettingKeyAuditRetentionDays 审计日志保留天数（0/缺省=永久保留）。
	SettingKeyAuditRetentionDays = "audit_retention_days"
)

// 浏览器可读取的配置。系统密钥、Webhook 地址和密钥均不在响应中返回。
var visibleSettings = []string{
	SettingKeySiteName,
	SettingKeyLanguage,
	SettingKeyTimezone,
	SettingKeyBackupNotificationEnabled,
	SettingKeyBandwidthLimit,
	SettingKeyAuditRetentionDays,
}

func (s *SettingsService) GetAll(ctx context.Context) (map[string]string, error) {
	items, err := s.configs.ListByKeys(ctx, visibleSettings)
	if err != nil {
		return nil, apperror.Internal("SETTINGS_LIST_FAILED", "无法获取系统设置", err)
	}
	result := make(map[string]string, len(items))
	for _, item := range items {
		if !item.Encrypted && slices.Contains(visibleSettings, item.Key) {
			result[item.Key] = item.Value
		}
	}
	return result, nil
}

func (s *SettingsService) Update(ctx context.Context, settings map[string]string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.updateLocked(ctx, settings, ""); err != nil {
		return nil, err
	}
	return s.GetAll(ctx)
}

func (s *SettingsService) updateLocked(ctx context.Context, settings map[string]string, revision string) error {
	// 在写入其他字段前检查清理周期，避免不合法的保留期被默认为永久保留。
	if raw, ok := settings[SettingKeyAuditRetentionDays]; ok {
		days, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || days < 0 || days > 3650 {
			return apperror.BadRequest("SETTINGS_RETENTION_INVALID", "审计保留期须为 0 到 3650 的整数天数", err)
		}
	}
	items := make([]model.SystemConfig, 0, len(visibleSettings)+2)
	for _, key := range visibleSettings {
		if value, ok := settings[key]; ok {
			items = append(items, model.SystemConfig{Key: key, Value: value})
		}
	}
	_, hasURL := settings[SettingKeyAuditWebhookURL]
	_, hasSecret := settings[SettingKeyAuditWebhookSecret]
	var next *auditWebhookConfig
	if hasURL || hasSecret {
		current, err := s.webhookItems(ctx)
		if err != nil {
			return err
		}
		if revision != "" && revision != webhookRevision(current) {
			return apperror.Conflict("SETTINGS_WEBHOOK_CHANGED", "审计推送配置已变更，请重新加载后确认", nil)
		}
		next, err = s.mergeWebhook(current, settings)
		if err != nil {
			return err
		}
		credentials, err := s.encodeWebhook(next)
		if err != nil {
			return err
		}
		items = append(items, credentials...)
	}
	if err := s.configs.UpsertMany(ctx, items); err != nil {
		return apperror.Internal("SETTINGS_UPDATE_FAILED", "无法更新系统设置", err)
	}
	// 提交后直接应用已校验的配置，避免请求取消导致二次读取失败。
	if next != nil && s.auditWebhook != nil {
		s.auditWebhook.SetWebhook(next.url, next.secret)
	}
	return nil
}
