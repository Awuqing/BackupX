package http

import (
	"strconv"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

// 复用原列表的过滤参数，额外校验分页范围和状态。恢复的 nodeId=0 代表本机。
func operationPageParams(c *gin.Context, status string, from, to *time.Time, positiveIDs ...*uint) (int, int, error) {
	invalid := func(message string) error { return apperror.BadRequest("RECORD_FILTER_INVALID", message, nil) }
	page, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("pageSize", "20"))
	if pageErr != nil || sizeErr != nil || page < 1 || size < 1 || size > 100 {
		return 0, 0, invalid("页码必须为正整数，每页 1 至 100 条")
	}
	if from != nil && to != nil && from.After(*to) {
		return 0, 0, invalid("开始时间不能晚于结束时间")
	}
	for _, id := range positiveIDs {
		if id != nil && *id == 0 {
			return 0, 0, invalid("编号必须为正整数")
		}
	}
	switch status {
	case "", "running", "success", "failed":
		return page, size, nil
	default:
		return 0, 0, invalid("记录状态无效")
	}
}

func (h *RestoreRecordHandler) Page(c *gin.Context) {
	filter, err := buildRestoreFilter(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	page, size, err := operationPageParams(c, filter.Status, filter.DateFrom, filter.DateTo, filter.TaskID, filter.BackupRecordID)
	if err != nil {
		response.Error(c, err)
		return
	}
	result, err := h.service.Page(c.Request.Context(), filter, page, size)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *VerificationHandler) Page(c *gin.Context) {
	filter, err := buildVerifyFilter(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	page, size, err := operationPageParams(c, filter.Status, filter.DateFrom, filter.DateTo, filter.TaskID, filter.BackupRecordID)
	if err != nil {
		response.Error(c, err)
		return
	}
	result, err := h.service.Page(c.Request.Context(), filter, page, size)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}

func (h *ReplicationHandler) Page(c *gin.Context) {
	filter, err := buildReplicationFilter(c)
	if err != nil {
		response.Error(c, err)
		return
	}
	page, size, err := operationPageParams(c, filter.Status, filter.DateFrom, filter.DateTo, filter.TaskID, filter.BackupRecordID, filter.DestTargetID)
	if err != nil {
		response.Error(c, err)
		return
	}
	result, err := h.service.Page(c.Request.Context(), filter, page, size)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, result)
}
