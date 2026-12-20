package http

import (
	"fmt"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type NotificationHandler struct {
	service      *service.NotificationService
	auditService *service.AuditService
}

func NewNotificationHandler(notificationService *service.NotificationService, auditService *service.AuditService) *NotificationHandler {
	return &NotificationHandler{service: notificationService, auditService: auditService}
}

func (h *NotificationHandler) List(c *gin.Context) {
	items, err := h.service.List(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, items)
}

func (h *NotificationHandler) Get(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	item, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, item)
}

func (h *NotificationHandler) Create(c *gin.Context) {
	var input service.NotificationUpsertInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("NOTIFICATION_INVALID", "通知配置参数不合法", err))
		return
	}
	item, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "notification", "create", "notification", fmt.Sprint(item.ID), item.Name, "创建通知渠道 "+item.Type)
	response.Success(c, item)
}

func (h *NotificationHandler) Update(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var input service.NotificationUpsertInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("NOTIFICATION_INVALID", "通知配置参数不合法", err))
		return
	}
	item, err := h.service.Update(c.Request.Context(), id, input)
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "notification", "update", "notification", fmt.Sprint(item.ID), item.Name, "更新通知渠道 "+item.Type)
	response.Success(c, item)
}

func (h *NotificationHandler) SetLoginOTP(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var input service.LoginOTPChannelInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("NOTIFICATION_OTP_INVALID", "请提供渠道版本、当前绑定和启用状态", err))
		return
	}
	if err := h.service.SetLoginOTP(c.Request.Context(), id, input); err != nil {
		response.Error(c, err)
		return
	}
	action, detail := "otp_assign", fmt.Sprintf("指定登录投递渠道，原渠道 ID %d", *input.PreviousID)
	if !*input.Enabled {
		action, detail = "otp_unassign", "解除登录投递渠道"
	}
	recordAudit(c, h.auditService, "notification", action, "notification", fmt.Sprint(id), "", detail)
	response.Success(c, gin.H{"id": id, "loginOtp": *input.Enabled})
}

func (h *NotificationHandler) Delete(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "notification", "delete", "notification", fmt.Sprint(id), "", "删除通知渠道")
	response.Success(c, gin.H{"deleted": true})
}

func (h *NotificationHandler) Test(c *gin.Context) {
	var input service.NotificationUpsertInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("NOTIFICATION_INVALID", "通知配置参数不合法", err))
		return
	}
	if err := h.service.Test(c.Request.Context(), input); err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "notification", "test", "notification", "", "", "测试未保存的通知配置 "+input.Type)
	response.Success(c, gin.H{"success": true})
}

func (h *NotificationHandler) TestSaved(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := h.service.TestSaved(c.Request.Context(), id); err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "notification", "test", "notification", fmt.Sprint(id), "", "测试已保存的通知渠道")
	response.Success(c, gin.H{"success": true})
}
