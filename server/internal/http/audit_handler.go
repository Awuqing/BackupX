package http

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"

	"github.com/gin-gonic/gin"
)

type AuditHandler struct {
	auditService *service.AuditService
}

func NewAuditHandler(auditService *service.AuditService) *AuditHandler {
	return &AuditHandler{auditService: auditService}
}

// List 多字段筛选分页查询审计日志。
// 支持参数：category, action, username, clientIp, targetType, targetId, keyword, dateFrom, dateTo, limit, offset。
// 向后兼容：若仅传 category + limit + offset，行为与旧版一致。
func (h *AuditHandler) List(c *gin.Context) {
	opts, err := parseAuditFilter(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	result, err := h.auditService.ListAdvanced(c.Request.Context(), opts)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

// Export 导出 CSV。同筛选参数，最多 10000 行。
// 文件名带时间戳避免浏览器缓存覆盖。
func (h *AuditHandler) Export(c *gin.Context) {
	opts, err := parseAuditFilter(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	// 导出不分页：覆盖掉 List 的默认 limit
	opts.Limit = 0
	opts.Offset = 0
	items, err := h.auditService.ExportAll(c.Request.Context(), opts)
	if err != nil {
		response.Error(c, err)
		return
	}
	filename := fmt.Sprintf("backupx-audit-%s.csv", time.Now().UTC().Format("20060102-150405"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	if err := writeAuditCSV(c.Writer, items); err != nil {
		c.Error(err)
	}
}

func writeAuditCSV(dst io.Writer, items []model.AuditLog) error {
	if _, err := io.WriteString(dst, "\ufeff"); err != nil {
		return err
	}
	writer := csv.NewWriter(dst)
	if err := writer.Write([]string{"时间", "用户", "类别", "动作", "目标类型", "目标 ID", "目标名", "详情", "客户端 IP", "审计 ID"}); err != nil {
		return err
	}
	for _, item := range items {
		if err := writer.Write([]string{
			item.CreatedAt.UTC().Format(time.RFC3339),
			csvText(item.Username), csvText(item.Category), csvText(item.Action),
			csvText(item.TargetType), csvText(item.TargetID), csvText(item.TargetName),
			csvText(item.Detail), csvText(item.ClientIP), strconv.FormatUint(uint64(item.ID), 10),
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

// parseAuditFilter 解析查询参数为 repository 选项。
func parseAuditFilter(c *gin.Context) (repository.AuditLogListOptions, error) {
	opts := repository.AuditLogListOptions{
		Category:   strings.TrimSpace(c.Query("category")),
		Action:     strings.TrimSpace(c.Query("action")),
		Username:   strings.TrimSpace(c.Query("username")),
		ClientIP:   strings.TrimSpace(c.Query("clientIp")),
		TargetType: strings.TrimSpace(c.Query("targetType")),
		TargetID:   strings.TrimSpace(c.Query("targetId")),
		Keyword:    strings.TrimSpace(c.Query("keyword")),
	}
	if v := strings.TrimSpace(c.Query("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 10000 {
			return opts, apperror.BadRequest("AUDIT_FILTER_INVALID", "limit 须为 1 到 10000 的整数", err)
		}
		opts.Limit = n
	}
	if v := strings.TrimSpace(c.Query("offset")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return opts, apperror.BadRequest("AUDIT_FILTER_INVALID", "offset 须为非负整数", err)
		}
		opts.Offset = n
	}
	if v := strings.TrimSpace(c.Query("dateFrom")); v != "" {
		parsed, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return opts, apperror.BadRequest("AUDIT_FILTER_INVALID", "dateFrom 必须为 RFC3339 时间格式", err)
		}
		opts.DateFrom = &parsed
	}
	if v := strings.TrimSpace(c.Query("dateTo")); v != "" {
		parsed, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return opts, apperror.BadRequest("AUDIT_FILTER_INVALID", "dateTo 必须为 RFC3339 时间格式", err)
		}
		opts.DateTo = &parsed
	}
	if opts.DateFrom != nil && opts.DateTo != nil && opts.DateTo.Before(*opts.DateFrom) {
		return opts, apperror.BadRequest("AUDIT_FILTER_INVALID", "结束时间不能早于开始时间", nil)
	}
	return opts, nil
}
