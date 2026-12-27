package http

import (
	"fmt"
	"sort"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type SettingsHandler struct {
	settingsService *service.SettingsService
	auditService    *service.AuditService
}

func NewSettingsHandler(settingsService *service.SettingsService, auditService *service.AuditService) *SettingsHandler {
	return &SettingsHandler{settingsService: settingsService, auditService: auditService}
}

func (h *SettingsHandler) Get(c *gin.Context) {
	settings, err := h.settingsService.GetAll(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, settings)
}

func (h *SettingsHandler) AuditWebhook(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	status, err := h.settingsService.AuditWebhookStatus(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, status)
}

func (h *SettingsHandler) UpdateAuditWebhook(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	fields, ok := decodeStringObject(c.Request.Body)
	for key := range fields {
		switch key {
		case "expectedRevision", "mode", "url", "secret":
		default:
			ok = false
		}
	}
	if !ok {
		response.Error(c, apperror.BadRequest("SETTINGS_WEBHOOK_INVALID", "审计推送参数不合法", nil))
		return
	}
	input := service.AuditWebhookUpdate{
		ExpectedRevision: fields["expectedRevision"], Mode: fields["mode"],
		URL: fields["url"], Secret: fields["secret"],
	}
	if err := h.settingsService.UpdateAuditWebhook(c.Request.Context(), input); err != nil {
		response.Error(c, err)
		return
	}
	detail := "停用审计推送并清空凭据"
	if input.Mode == "signed" {
		detail = "配置审计推送并启用签名"
	}
	if input.Mode == "unsigned" {
		detail = "配置审计推送，未启用签名"
	}
	recordAudit(c, h.auditService, "settings", "update", "settings", "", "", detail)
	response.Success(c, gin.H{"saved": true})
}

func (h *SettingsHandler) Update(c *gin.Context) {
	input, ok := decodeStringObject(c.Request.Body)
	if !ok {
		response.Error(c, apperror.BadRequest("SETTINGS_INVALID", "设置参数不合法", nil))
		return
	}
	settings, err := h.settingsService.Update(c.Request.Context(), input)
	if err != nil {
		response.Error(c, err)
		return
	}
	keys := make([]string, 0, len(settings)+2)
	for k := range input {
		if _, visible := settings[k]; visible || k == service.SettingKeyAuditWebhookURL || k == service.SettingKeyAuditWebhookSecret {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	recordAudit(c, h.auditService, "settings", "update", "settings", "", "", fmt.Sprintf("修改设置: %s", strings.Join(keys, ", ")))
	response.Success(c, settings)
}
