package http

import (
	"encoding/json"
	"fmt"
	"io"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"

	"github.com/gin-gonic/gin"
)

// TaskExportHandler 提供任务配置 JSON 导入/导出。
type TaskExportHandler struct {
	service      *service.TaskExportService
	auditService *service.AuditService
}

func NewTaskExportHandler(s *service.TaskExportService, audit *service.AuditService) *TaskExportHandler {
	return &TaskExportHandler{service: s, auditService: audit}
}

// Export GET /api/backup/tasks/export?ids=1,2,3
// 无 ids 参数时导出全部任务。返回 application/json + Content-Disposition。
func (h *TaskExportHandler) Export(c *gin.Context) {
	var taskIDs []uint
	if values, present := c.GetQueryArray("ids"); present {
		if len(values) != 1 {
			response.Error(c, apperror.BadRequest("TASK_EXPORT_IDS_INVALID", "请使用一个逗号分隔的任务编号列表", nil))
			return
		}
		for _, part := range strings.Split(values[0], ",") {
			id, err := strconv.ParseUint(strings.TrimSpace(part), 10, 32)
			if err != nil || id == 0 {
				response.Error(c, apperror.BadRequest("TASK_EXPORT_IDS_INVALID", "导出任务编号无效", nil))
				return
			}
			taskIDs = append(taskIDs, uint(id))
		}
	}
	payload, err := h.service.Export(c.Request.Context(), taskIDs)
	if err != nil {
		response.Error(c, err)
		return
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		response.Error(c, apperror.Internal("TASK_EXPORT_MARSHAL_FAILED", "无法序列化导出内容", err))
		return
	}
	filename := fmt.Sprintf("backupx-tasks-%s.json", time.Now().UTC().Format("20060102-150405"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	c.Data(stdhttp.StatusOK, "application/json; charset=utf-8", data)
	recordAudit(c, h.auditService, "backup_task", "export", "backup_task", "", "",
		fmt.Sprintf("导出 %d 个任务的配置为 JSON", payload.TaskCount))
}

func (h *TaskExportHandler) PreviewImport(c *gin.Context) {
	h.processImport(c, true)
}

func (h *TaskExportHandler) Import(c *gin.Context) {
	h.processImport(c, false)
}

func (h *TaskExportHandler) processImport(c *gin.Context, preview bool) {
	const maxSize = 1 << 20
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxSize+1))
	if err != nil {
		response.Error(c, apperror.BadRequest("TASK_IMPORT_INVALID", "无法读取请求体", err))
		return
	}
	if len(body) == 0 {
		response.Error(c, apperror.BadRequest("TASK_IMPORT_INVALID", "请求体为空", nil))
		return
	}
	if len(body) > maxSize {
		response.Error(c, apperror.New(stdhttp.StatusRequestEntityTooLarge, "TASK_IMPORT_TOO_LARGE", "导入文件过大（上限 1 MiB）", nil))
		return
	}
	var payload struct {
		service.ExportPayload
		service.TaskImportOptions
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		response.Error(c, apperror.BadRequest("TASK_IMPORT_INVALID", "JSON 格式不合法", err))
		return
	}
	if len(payload.Tasks) == 0 {
		response.Error(c, apperror.BadRequest("TASK_IMPORT_INVALID", "文件中未包含任何任务", nil))
		return
	}
	if preview {
		if len(payload.DatabasePasswords) != 0 {
			response.Error(c, apperror.BadRequest("TASK_IMPORT_INVALID", "预览请求不能包含数据库密码", nil))
			return
		}
		items, err := h.service.PreviewImport(c.Request.Context(), payload.ExportPayload)
		if err != nil {
			response.Error(c, err)
			return
		}
		response.Success(c, items)
		return
	}
	results, err := h.service.ImportWithOptions(c.Request.Context(), payload.ExportPayload, payload.TaskImportOptions)
	if err != nil {
		response.Error(c, err)
		return
	}
	succ := 0
	skipped := 0
	for _, r := range results {
		if r.Success && !r.Skipped {
			succ++
		} else if r.Skipped {
			skipped++
		}
	}
	recordAudit(c, h.auditService, "backup_task", "import", "backup_task", "", "",
		fmt.Sprintf("从 JSON 导入任务：创建 %d / 跳过 %d / 失败 %d", succ, skipped, len(results)-succ-skipped))
	response.Success(c, results)
}
