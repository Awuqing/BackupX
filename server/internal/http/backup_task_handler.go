package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type BackupTaskHandler struct {
	service      *service.BackupTaskService
	auditService *service.AuditService
}

// describeTaskInput 提取审计日志中通用的调度和存储目标描述。
func describeTaskInput(input service.BackupTaskUpsertInput) (cronDesc string, storageCount int) {
	cronDesc = "仅手动执行"
	if input.CronExpr != "" {
		cronDesc = input.CronExpr
	}
	storageCount = len(input.StorageTargetIDs)
	if storageCount == 0 && input.StorageTargetID > 0 {
		storageCount = 1
	}
	return
}

func NewBackupTaskHandler(taskService *service.BackupTaskService, auditService *service.AuditService) *BackupTaskHandler {
	return &BackupTaskHandler{service: taskService, auditService: auditService}
}

func (h *BackupTaskHandler) List(c *gin.Context) {
	items, err := h.service.List(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, items)
}

func (h *BackupTaskHandler) Calendar(c *gin.Context) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	invalid := apperror.BadRequest("BACKUP_TASK_CALENDAR_INVALID", "请检查日期偏移、天数及任务编号", err)
	if err != nil {
		response.Error(c, invalid)
		return
	}
	offset, days := 0, 7
	var taskID uint
	for name, values := range query {
		// 日期和任务编号只接受无符号十进制文本，且不能超过本机 int 范围。
		if len(values) != 1 || strings.HasPrefix(values[0], "+") || strings.HasPrefix(values[0], "-") {
			response.Error(c, invalid)
			return
		}
		value, err := strconv.Atoi(values[0])
		if err != nil {
			response.Error(c, invalid)
			return
		}
		switch {
		case name == "offset":
			offset = value
		case name == "days":
			days = value
		case name == "taskId" && value > 0:
			taskID = uint(value)
		default:
			response.Error(c, invalid)
			return
		}
	}
	result, err := h.service.Calendar(c.Request.Context(), offset, days, taskID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

// ListTags 返回系统内所有任务用过的唯一标签列表，供前端标签选择器的建议词。
func (h *BackupTaskHandler) ListTags(c *gin.Context) {
	tags, err := h.service.ListTags(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, tags)
}

func (h *BackupTaskHandler) Get(c *gin.Context) {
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

func (h *BackupTaskHandler) PreviewCalendar(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	input := service.CalendarPreviewInput{Days: 7}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_CALENDAR_INVALID", "请检查任务日历试排参数", err))
		return
	}
	result, err := h.service.PreviewCalendar(c.Request.Context(), input)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *BackupTaskHandler) PreviewSchedule(c *gin.Context) {
	var input service.SchedulePreviewInput
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_INVALID", "请检查 Cron 和维护窗口的格式与长度", err))
		return
	}
	items, err := service.PreviewTaskSchedule(input)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, items)
}

func (h *BackupTaskHandler) PreviewRetention(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	defaults := service.DefaultBackupTaskInput()
	input := service.RetentionPreviewInput{RetentionDays: defaults.RetentionDays, MaxBackups: defaults.MaxBackups}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("RETENTION_INVALID", "保留天数和份数必须为非负整数", err))
		return
	}
	result, err := h.service.PreviewRetention(c.Request.Context(), id, input)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *BackupTaskHandler) Create(c *gin.Context) {
	input := service.DefaultBackupTaskInput()
	input.Enabled = true
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_INVALID", "备份任务参数不合法", err))
		return
	}
	item, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		response.Error(c, err)
		return
	}
	cronDesc, storageCount := describeTaskInput(input)
	recordAudit(c, h.auditService, "backup_task", "create", "backup_task", fmt.Sprintf("%d", item.ID), item.Name,
		fmt.Sprintf("创建备份任务「%s」，类型: %s, 调度: %s, 存储: %d 个目标", item.Name, input.Type, cronDesc, storageCount))
	response.Success(c, item)
}

func (h *BackupTaskHandler) Update(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	// 版本只属于完整编辑请求，不写入创建参数或模板。区分省略与显式 null。
	input := struct {
		service.BackupTaskUpsertInput
		ExpectedUpdatedAt json.RawMessage `json:"expectedUpdatedAt"`
	}{BackupTaskUpsertInput: service.DefaultBackupTaskInput()}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_INVALID", "备份任务参数不合法", err))
		return
	}
	var expected *time.Time
	if input.ExpectedUpdatedAt != nil {
		if err := json.Unmarshal(input.ExpectedUpdatedAt, &expected); err != nil || expected == nil || expected.IsZero() {
			response.Error(c, apperror.BadRequest("BACKUP_TASK_INVALID", "任务版本时间无效", err))
			return
		}
	}
	item, err := h.service.UpdateIfUnchanged(c.Request.Context(), id, input.BackupTaskUpsertInput, expected)
	if err != nil {
		response.Error(c, err)
		return
	}
	updCronDesc, updStorageCount := describeTaskInput(input.BackupTaskUpsertInput)
	recordAudit(c, h.auditService, "backup_task", "update", "backup_task", fmt.Sprintf("%d", item.ID), item.Name,
		fmt.Sprintf("更新备份任务「%s」，类型: %s, 调度: %s, 存储: %d 个目标", item.Name, input.Type, updCronDesc, updStorageCount))
	response.Success(c, item)
}

func (h *BackupTaskHandler) UpdateSchedule(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	fields, ok := decodeStringObject(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10))
	updatedAt, err := time.Parse(time.RFC3339Nano, fields["updatedAt"])
	if !ok || len(fields) != 3 || err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_INVALID", "请提供计划类型、Cron 表达式和原任务版本", err))
		return
	}
	item, err := h.service.UpdateSchedule(c.Request.Context(), id, fields["kind"], fields["cronExpr"], updatedAt)
	if err != nil {
		response.Error(c, err)
		return
	}
	if item.Changed {
		label := "备份"
		if item.Kind == "verify" {
			label = "验证"
		}
		recordAudit(c, h.auditService, "backup_task", "update", "backup_task", fmt.Sprintf("%d", id), item.TaskName,
			fmt.Sprintf("更新任务「%s」的%s计划为 %s", item.TaskName, label, item.CronExpr))
	}
	response.Success(c, item)
}

func (h *BackupTaskHandler) Delete(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var expected *string
	if value, ok := c.GetQuery("expectedRevision"); ok {
		expected = &value
	}
	result, err := h.service.DeleteIfUnchanged(c.Request.Context(), id, expected)
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "backup_task", "delete", "backup_task", fmt.Sprintf("%d", id), result.TaskName,
		fmt.Sprintf("删除备份任务「%s」(ID: %d)，清理记录 %d 条，删除文件 %d 个，已排队的 Agent 文件清理 %d 个", result.TaskName, id, result.RecordCount, result.CleanedFiles, result.QueuedFiles))
	response.Success(c, gin.H{"deleted": true})
}

// 在开始第一项操作前检查整批范围，避免零值静默丢失或同一任务重复执行。
func validBatchTaskIDs(ids []uint) bool {
	seen := make(map[uint]bool, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(ids) > 0
}

// BatchToggle / BatchDelete 批量操作。
// Body: {"ids": [1,2,3], "enabled": true}  (enabled 仅 toggle 用)
func (h *BackupTaskHandler) BatchToggle(c *gin.Context) {
	var input struct {
		IDs     []uint `json:"ids" binding:"required,min=1"`
		Enabled *bool  `json:"enabled" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || !validBatchTaskIDs(input.IDs) {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_BATCH_INVALID", "批量操作参数不合法", err))
		return
	}
	results := h.service.BatchToggle(c.Request.Context(), input.IDs, *input.Enabled)
	succ := 0
	for _, r := range results {
		if r.Success {
			succ++
		}
	}
	action := "batch_enable"
	label := "启用"
	if !*input.Enabled {
		action = "batch_disable"
		label = "停用"
	}
	recordAudit(c, h.auditService, "backup_task", action, "backup_task", "", "",
		fmt.Sprintf("批量%s %d/%d 个任务", label, succ, len(results)))
	response.Success(c, results)
}

func (h *BackupTaskHandler) PreviewRemoval(c *gin.Context) {
	var input struct {
		IDs []uint `json:"ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_BATCH_INVALID", "请选择要预览的任务", err))
		return
	}
	items, err := h.service.PreviewRemoval(c.Request.Context(), input.IDs)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, items)
}

func (h *BackupTaskHandler) BatchDelete(c *gin.Context) {
	var input struct {
		IDs               []uint          `json:"ids" binding:"required,min=1"`
		ExpectedRevisions map[uint]string `json:"expectedRevisions"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || !validBatchTaskIDs(input.IDs) {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_BATCH_INVALID", "批量删除参数不合法", err))
		return
	}
	for _, id := range input.IDs {
		if input.ExpectedRevisions != nil && input.ExpectedRevisions[id] == "" {
			response.Error(c, apperror.BadRequest("BACKUP_TASK_BATCH_INVALID", "缺少任务预览版本", nil))
			return
		}
	}
	results := h.service.BatchDeleteIfUnchanged(c.Request.Context(), input.IDs, input.ExpectedRevisions)
	succ := 0
	for _, r := range results {
		if r.Success {
			succ++
		}
	}
	recordAudit(c, h.auditService, "backup_task", "batch_delete", "backup_task", "", "",
		fmt.Sprintf("批量删除 %d/%d 个任务", succ, len(results)))
	response.Success(c, results)
}

func (h *BackupTaskHandler) Toggle(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var input service.BackupTaskToggleInput
	if err := c.ShouldBindJSON(&input); err != nil && err.Error() != "EOF" {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_TOGGLE_INVALID", "备份任务启停参数不合法", err))
		return
	}
	current, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	enabled := !current.Enabled
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	item, err := h.service.Toggle(c.Request.Context(), id, enabled)
	if err != nil {
		response.Error(c, err)
		return
	}
	action := "enable"
	actionLabel := "启用"
	if !enabled {
		action = "disable"
		actionLabel = "停用"
	}
	recordAudit(c, h.auditService, "backup_task", action, "backup_task", fmt.Sprintf("%d", id), item.Name,
		fmt.Sprintf("%s备份任务「%s」", actionLabel, item.Name))
	response.Success(c, item)
}
