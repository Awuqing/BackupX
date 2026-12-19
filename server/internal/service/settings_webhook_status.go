package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

// AuditWebhookStatus 不返回地址、签名密钥及其部分内容。
type AuditWebhookStatus struct {
	Enabled     bool       `json:"enabled"`
	Signed      bool       `json:"signed"`
	Encrypted   bool       `json:"encrypted"`
	Unavailable bool       `json:"unavailable"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
	Revision    string     `json:"revision"`
}

type AuditWebhookUpdate struct {
	ExpectedRevision string `json:"expectedRevision"`
	Mode             string `json:"mode"`
	URL              string `json:"url"`
	Secret           string `json:"secret"`
}

// 只用数据库行标识和更新时间检测并发编辑，版本标识不依赖凭据内容。
func webhookRevision(items []model.SystemConfig) string {
	revision := "v1"
	for _, item := range items {
		revision += "-" + strconv.FormatUint(uint64(item.ID), 10) + "." + strconv.FormatInt(item.UpdatedAt.UnixNano(), 10)
	}
	return revision
}

func (s *SettingsService) AuditWebhookStatus(ctx context.Context) (*AuditWebhookStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.webhookItems(ctx)
	if err != nil {
		return nil, err
	}
	status := &AuditWebhookStatus{Revision: webhookRevision(items)}
	legacy := false
	for _, item := range items {
		if status.UpdatedAt == nil || item.UpdatedAt.After(*status.UpdatedAt) {
			at := item.UpdatedAt.UTC()
			status.UpdatedAt = &at
		}
		if item.Value != "" && !item.Encrypted {
			legacy = true
		}
	}
	hook, err := s.decodeWebhook(items)
	if err != nil {
		// 允许管理员完整替换或清空无法解密的旧配置，不复用其中任何字段。
		status.Unavailable = true
		return status, nil
	}
	status.Enabled = hook.url != ""
	status.Signed = status.Enabled && hook.secret != ""
	status.Encrypted = status.Enabled && !legacy
	return status, nil
}

func (s *SettingsService) UpdateAuditWebhook(ctx context.Context, input AuditWebhookUpdate) error {
	if strings.TrimSpace(input.ExpectedRevision) == "" {
		return apperror.BadRequest("SETTINGS_WEBHOOK_REVISION_REQUIRED", "请先读取当前审计推送状态", nil)
	}
	valid := false
	switch input.Mode {
	case "disabled":
		valid = input.URL == "" && input.Secret == ""
	case "signed":
		valid = strings.TrimSpace(input.URL) != "" && strings.TrimSpace(input.Secret) != ""
	case "unsigned":
		valid = strings.TrimSpace(input.URL) != "" && input.Secret == ""
	}
	if !valid {
		return apperror.BadRequest("SETTINGS_WEBHOOK_MODE_INVALID", "审计推送方式与接收地址或签名密钥不匹配", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateLocked(ctx, map[string]string{SettingKeyAuditWebhookURL: input.URL, SettingKeyAuditWebhookSecret: input.Secret}, input.ExpectedRevision)
}
