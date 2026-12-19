package http

import (
	"errors"
	"fmt"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type BackupRunHandler struct {
	service      *service.BackupExecutionService
	auditService *service.AuditService
}

func NewBackupRunHandler(executionService *service.BackupExecutionService, auditService *service.AuditService) *BackupRunHandler {
	return &BackupRunHandler{service: executionService, auditService: auditService}
}

func (h *BackupRunHandler) Run(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	record, err := h.service.RunTaskByID(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "backup_task", "run", "backup_task", fmt.Sprintf("%d", id), "", "手动触发备份")
	response.Success(c, record)
}

// BatchRun 批量触发备份任务。best-effort：单个失败不影响其他。
// Body: {"ids": [1,2,3]}
func (h *BackupRunHandler) BatchRun(c *gin.Context) {
	var input struct {
		IDs []uint `json:"ids" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&input); err != nil || !validBatchTaskIDs(input.IDs) {
		response.Error(c, apperror.BadRequest("BACKUP_TASK_BATCH_INVALID", "批量执行参数不合法", err))
		return
	}
	results := make([]service.BatchResult, 0, len(input.IDs))
	succ := 0
	for _, id := range input.IDs {
		record, err := h.service.RunTaskByID(c.Request.Context(), id)
		item := batchRunResult(id, record, err)
		if item.Success {
			succ++
		}
		results = append(results, item)
	}
	recordAudit(c, h.auditService, "backup_task", "batch_run", "backup_task", "", "",
		fmt.Sprintf("批量触发备份 %d/%d", succ, len(results)))
	response.Success(c, results)
}

// success 仅表示已受理。服务端异常可能发生在创建记录之后，客户端需先核对历史。
func batchRunResult(id uint, record *service.BackupRecordDetail, err error) service.BatchResult {
	if err == nil && record != nil && record.ID != 0 && record.TaskID == id {
		return service.BatchResult{ID: id, Name: record.TaskName, RecordID: record.ID, Success: true}
	}
	var appErr *apperror.AppError
	if errors.As(err, &appErr) && appErr.Status < 500 {
		return service.BatchResult{ID: id, Error: appErr.Message}
	}
	return service.BatchResult{ID: id, Unconfirmed: true, Error: "无法确认任务是否已启动，请先核对备份记录"}
}
