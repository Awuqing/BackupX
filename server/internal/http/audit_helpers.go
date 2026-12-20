package http

import (
	"strconv"

	"backupx/server/internal/service"
	"github.com/gin-gonic/gin"
)

// recordAudit 从 gin context 中提取用户信息并记录审计日志（nil 安全）
func recordAudit(c *gin.Context, auditService *service.AuditService, category, action, targetType, targetID, targetName, detail string) {
	if auditService == nil {
		return
	}
	subject := c.GetString(contextUserSubjectKey)
	username := c.GetString(contextUsernameKey)
	if username == "" {
		username = subject
	}
	// JWT 的 subject 是数字用户 ID。API Key 保留 api_key:<id> 标识，没有关联用户 ID。
	var userID uint
	if id, err := strconv.ParseUint(subject, 10, strconv.IntSize); err == nil {
		userID = uint(id)
	}
	auditService.Record(service.AuditEntry{
		UserID:     userID,
		Username:   username,
		Category:   category,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		TargetName: targetName,
		Detail:     detail,
		ClientIP:   c.ClientIP(),
	})
}
