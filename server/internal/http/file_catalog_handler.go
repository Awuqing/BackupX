package http

import (
	"net/http"
	"strconv"

	"backupx/server/internal/apperror"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *BackupRecordHandler) FilePoints(c *gin.Context) {
	taskID, taskErr := strconv.ParseUint(c.Query("taskId"), 10, 32)
	beforeID, beforeErr := strconv.ParseUint(c.DefaultQuery("beforeId", "0"), 10, 32)
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "30"))
	if taskErr != nil || beforeErr != nil || limitErr != nil {
		response.Error(c, apperror.BadRequest("FILE_POINTS_INVALID", "请检查任务和恢复点分页参数", nil))
		return
	}
	items, err := h.service.FilePoints(c.Request.Context(), uint(taskID), uint(beforeID), limit)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, items)
}

func bindCatalogQuery(c *gin.Context, input any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if err := c.ShouldBindJSON(input); err != nil {
		response.Error(c, apperror.BadRequest("FILE_QUERY_INVALID", "文件查询参数格式不合法", err))
		return false
	}
	return true
}

func (h *BackupRecordHandler) BrowseFiles(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	var input service.BrowseFilesInput
	if !ok || !bindCatalogQuery(c, &input) {
		return
	}
	result, err := h.service.BrowseFiles(c.Request.Context(), id, input)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *BackupRecordHandler) FileHistory(c *gin.Context) {
	var input service.FileHistoryInput
	if !bindCatalogQuery(c, &input) {
		return
	}
	result, err := h.service.FileHistory(c.Request.Context(), input)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}
