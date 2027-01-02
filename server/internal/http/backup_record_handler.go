package http

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup/retention"
	"backupx/server/internal/model"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type BackupRecordHandler struct {
	service        *service.BackupRecordService
	restoreService *service.RestoreService
	auditService   *service.AuditService
}

func NewBackupRecordHandler(recordService *service.BackupRecordService, restoreService *service.RestoreService, auditService *service.AuditService) *BackupRecordHandler {
	return &BackupRecordHandler{service: recordService, restoreService: restoreService, auditService: auditService}
}

func (h *BackupRecordHandler) List(c *gin.Context) {
	filter, err := buildRecordFilter(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	items, err := h.service.List(c.Request.Context(), filter)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, items)
}

// Page 保持原列表接口的数组响应不变，控制台单独使用分页查询。
func (h *BackupRecordHandler) Page(c *gin.Context) {
	filter, err := buildRecordFilter(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	invalid := func(message string) {
		response.Error(c, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", message, nil))
	}
	page, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if pageErr != nil || sizeErr != nil {
		invalid("页码和每页条数必须为整数")
		return
	}
	if filter.TaskID != nil && *filter.TaskID == 0 {
		invalid("taskId 不合法")
		return
	}
	if filter.DateFrom != nil && filter.DateTo != nil && filter.DateFrom.After(*filter.DateTo) {
		invalid("开始时间不能晚于结束时间")
		return
	}
	switch filter.Status {
	case "", model.BackupRecordStatusSuccess, model.BackupRecordStatusFailed, model.BackupRecordStatusRunning, model.BackupRecordStatusDeleting:
	default:
		invalid("备份状态无效")
		return
	}
	filter.BackupKind = strings.TrimSpace(c.Query("backupKind"))
	switch filter.BackupKind {
	case "", model.BackupKindFull, model.BackupKindDifferential, model.BackupKindRepository, model.BackupKindBinlog:
	default:
		invalid("备份种类无效")
		return
	}
	if raw := c.Query("storageTargetId"); raw != "" {
		id, ok := parseUintString(raw)
		if !ok || id == 0 {
			invalid("storageTargetId 不合法")
			return
		}
		filter.StorageTargetID = &id
	}
	if raw := c.Query("additionalTargetId"); raw != "" {
		id, ok := parseUintString(raw)
		if !ok || id == 0 {
			invalid("additionalTargetId 不合法")
			return
		}
		filter.AdditionalTargetID = &id
	}
	if raw := c.Query("locked"); raw != "" {
		locked, err := strconv.ParseBool(raw)
		if err != nil {
			invalid("locked 必须为布尔值")
			return
		}
		filter.Locked = &locked
	}
	if raw := c.Query("partial"); raw != "" {
		partial, err := strconv.ParseBool(raw)
		if err != nil || (partial && filter.Status != "" && filter.Status != model.BackupRecordStatusSuccess) {
			invalid("partial 必须为布尔值，部分写入仅适用于成功记录")
			return
		}
		filter.PartialOnly = partial
	}
	filter.Query = strings.TrimSpace(c.Query("q"))
	if len([]rune(filter.Query)) > 128 {
		invalid("关键词不能超过 128 个字符")
		return
	}
	result, err := h.service.Page(c.Request.Context(), filter, page, size)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *BackupRecordHandler) ArchiveConflicts(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	taskID, ok := parseUintString(c.DefaultQuery("taskId", "0"))
	page, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if !ok || (taskID == 0 && c.Query("taskId") != "") || pageErr != nil || sizeErr != nil {
		response.Error(c, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", "任务编号、页码或每页条数无效", nil))
		return
	}
	result, err := h.service.ArchiveConflicts(c.Request.Context(), taskID, page, size)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *BackupRecordHandler) Get(c *gin.Context) {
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

// Contents 返回备份记录的文件清单（内容浏览，只读）。
func (h *BackupRecordHandler) Contents(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	contents, err := h.service.ListContents(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, contents)
}

func (h *BackupRecordHandler) StreamLogs(c *gin.Context) {
	streamRecordLogs(c, h.service.SubscribeLogs)
}

func (h *BackupRecordHandler) Download(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	result, err := h.service.Download(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	streamArtifact(c, result.Reader, result.Size, result.FileName)
}

// Restore 启动一次异步恢复并返回 restoreRecordId；实际执行路由由 RestoreService
// 根据备份记录的 NodeID 决定（本地 Master or 远程 Agent）。
func (h *BackupRecordHandler) Restore(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if h.restoreService == nil {
		response.Error(c, apperror.Internal("RESTORE_SERVICE_DISABLED", "恢复服务未启用", nil))
		return
	}
	triggeredBy := ""
	if subject, exists := c.Get(contextUserSubjectKey); exists {
		triggeredBy = strings.TrimSpace(fmt.Sprintf("%v", subject))
	}
	body, err := decodeRestoreInput(c.Request.Body)
	if err != nil {
		response.Error(c, apperror.BadRequest("INVALID_INPUT", "恢复请求格式不合法", err))
		return
	}
	detail, err := h.restoreService.StartWithOptions(c.Request.Context(), id, triggeredBy, body)
	if err != nil {
		response.Error(c, err)
		return
	}
	description := fmt.Sprintf("启动恢复 (备份记录 ID: %d, 恢复记录 ID: %d)", id, detail.ID)
	if detail.NewDirectoryOnly {
		description += "，仅写入新目录"
	}
	if detail.SelectedPathCount > 0 {
		description += fmt.Sprintf("，按需恢复 %d 个路径", detail.SelectedPathCount)
	}
	if detail.SourceTargetID != 0 {
		description += fmt.Sprintf("，使用指定副本（存储 #%d）", detail.SourceTargetID)
	}
	recordAudit(c, h.auditService, "backup_record", "restore", "backup_record", fmt.Sprintf("%d", id), "", description)
	response.Success(c, detail)
}

func (h *BackupRecordHandler) RestoreSources(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if h.restoreService == nil {
		response.Error(c, apperror.Internal("RESTORE_SERVICE_DISABLED", "恢复服务未启用", nil))
		return
	}
	options, err := h.restoreService.ListSources(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, options)
}

func (h *BackupRecordHandler) Delete(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), id); errors.Is(err, retention.ErrPending) {
		recordAudit(c, h.auditService, "backup_record", "delete", "backup_record", fmt.Sprintf("%d", id), "",
			fmt.Sprintf("备份记录 #%d 等待节点确认清理", id))
		c.JSON(http.StatusAccepted, response.Envelope{Code: "OK", Message: "accepted", Data: gin.H{"deleted": false, "pending": true}})
		return
	} else if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "backup_record", "delete", "backup_record", fmt.Sprintf("%d", id), "",
		fmt.Sprintf("删除备份记录 (ID: %d)", id))
	response.Success(c, gin.H{"deleted": true})
}

// SetLock 设置/解除备份记录的保留锁定（法律保留）。
func (h *BackupRecordHandler) SetLock(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var input struct {
		Locked bool `json:"locked"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_RECORD_LOCK_INVALID", "锁定参数不合法", err))
		return
	}
	detail, err := h.service.SetLock(c.Request.Context(), id, input.Locked)
	if err != nil {
		response.Error(c, err)
		return
	}
	action, desc := "unlock", fmt.Sprintf("解除备份记录保留锁定 (ID: %d)", id)
	if input.Locked {
		action, desc = "lock", fmt.Sprintf("设置备份记录保留锁定 (ID: %d)", id)
	}
	recordAudit(c, h.auditService, "backup_record", action, "backup_record", fmt.Sprintf("%d", id), "", desc)
	response.Success(c, detail)
}

func (h *BackupRecordHandler) BatchDelete(c *gin.Context) {
	var input struct {
		IDs []uint `json:"ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_RECORD_BATCH_INVALID", "批量删除参数不合法", err))
		return
	}
	deleted, pending := 0, 0
	for _, id := range input.IDs {
		if err := h.service.Delete(c.Request.Context(), id); errors.Is(err, retention.ErrPending) {
			pending++
		} else if err == nil {
			deleted++
		}
	}
	recordAudit(c, h.auditService, "backup_record", "batch_delete", "backup_record", "", "", fmt.Sprintf("批量删除 %d 条备份记录，%d 条等待节点确认", deleted, pending))
	response.Success(c, gin.H{"deleted": deleted, "pending": pending})
}

func buildRecordFilter(c *gin.Context) (service.BackupRecordListInput, error) {
	var filter service.BackupRecordListInput
	if taskIDValue := strings.TrimSpace(c.Query("taskId")); taskIDValue != "" {
		parsed, ok := parseUintString(taskIDValue)
		if !ok {
			return filter, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", "taskId 不合法", nil)
		}
		filter.TaskID = &parsed
	}
	if raw := strings.TrimSpace(c.Query("nodeId")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return filter, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", "nodeId 不合法", err)
		}
		id := uint(parsed)
		filter.NodeID = &id
	}
	filter.Status = strings.TrimSpace(c.Query("status"))
	if dateFrom := strings.TrimSpace(c.Query("dateFrom")); dateFrom != "" {
		parsed, err := time.Parse(time.RFC3339, dateFrom)
		if err != nil {
			return filter, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", "dateFrom 必须为 RFC3339 时间格式", err)
		}
		filter.DateFrom = &parsed
	}
	if dateTo := strings.TrimSpace(c.Query("dateTo")); dateTo != "" {
		parsed, err := time.Parse(time.RFC3339, dateTo)
		if err != nil {
			return filter, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", "dateTo 必须为 RFC3339 时间格式", err)
		}
		filter.DateTo = &parsed
	}
	return filter, nil
}

func parseUintString(value string) (uint, bool) {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 0)
	if err != nil {
		return 0, false
	}
	return uint(parsed), true
}
