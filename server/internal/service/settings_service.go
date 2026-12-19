package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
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
	auditWebhook AuditWebhookConfigurer
}

func NewSettingsService(configs settingsStore) *SettingsService {
	return &SettingsService{configs: configs}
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
	return s.syncWebhook(ctx)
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

func (s *SettingsService) syncWebhook(ctx context.Context) error {
	items, err := s.configs.ListByKeys(ctx, []string{SettingKeyAuditWebhookURL, SettingKeyAuditWebhookSecret})
	if err != nil {
		return apperror.Internal("SETTINGS_WEBHOOK_FAILED", "无法加载审计推送配置", err)
	}
	var url, secret string
	for _, item := range items {
		switch item.Key {
		case SettingKeyAuditWebhookURL:
			url = item.Value
		case SettingKeyAuditWebhookSecret:
			secret = item.Value
		}
	}
	s.auditWebhook.SetWebhook(url, secret)
	return nil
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
	// 在写入其他字段前检查清理周期，避免不合法的保留期被默认为永久保留。
	if raw, ok := settings[SettingKeyAuditRetentionDays]; ok {
		days, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || days < 0 || days > 3650 {
			return nil, apperror.BadRequest("SETTINGS_RETENTION_INVALID", "审计保留期须为 0 到 3650 的整数天数", err)
		}
	}
	auditWebhookTouched := false
	items := make([]model.SystemConfig, 0, len(visibleSettings)+2)
	for key, value := range settings {
		isWebhook := key == SettingKeyAuditWebhookURL || key == SettingKeyAuditWebhookSecret
		if !isWebhook && !slices.Contains(visibleSettings, key) {
			continue
		}
		items = append(items, model.SystemConfig{Key: key, Value: value})
		if isWebhook {
			auditWebhookTouched = true
		}
	}
	if err := s.configs.UpsertMany(ctx, items); err != nil {
		return nil, apperror.Internal("SETTINGS_UPDATE_FAILED", "无法更新系统设置", err)
	}
	// audit webhook 配置变化：立即同步到 AuditService，避免重启才生效
	if auditWebhookTouched && s.auditWebhook != nil {
		if err := s.syncWebhook(ctx); err != nil {
			return nil, err
		}
	}
	return s.GetAll(ctx)
}
