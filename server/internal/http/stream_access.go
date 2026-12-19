package http

import (
	"context"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

const streamAccessKey = "streamAccess"
const streamCheckInterval = 15 * time.Second

// 每条 SSE 连接只在其处理协程中检查权限。高频日志共享同一轮结果，避免逐行读库。
type streamAccess struct {
	check   func(context.Context) (bool, error)
	expires time.Time
	next    time.Time
}

func startStream(c *gin.Context) *streamAccess {
	value, ok := c.Get(streamAccessKey)
	access, valid := value.(*streamAccess)
	if !ok || !valid || access == nil || access.check == nil {
		response.Error(c, apperror.Unauthorized("AUTH_REQUIRED", "请先登录", nil))
		return nil
	}
	access.next = time.Now().Add(streamCheckInterval)
	return access
}

func (s *streamAccess) allowed(ctx context.Context, heartbeat bool) bool {
	now := time.Now()
	if ctx.Err() != nil || (!s.expires.IsZero() && !now.Before(s.expires)) {
		return false
	}
	if !heartbeat && now.Before(s.next) {
		return true
	}
	active, err := s.check(ctx)
	if err != nil || !active {
		return false
	}
	s.next = now.Add(streamCheckInterval)
	return true
}
