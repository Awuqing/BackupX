package http

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type subscribeLogs func(context.Context, uint, int) (<-chan backup.LogEvent, func(), error)

// LogHub 负责一次性回放历史及后续增量。额外读取详情快照会重复发送整段历史。
func streamRecordLogs(c *gin.Context, subscribe subscribeLogs) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	access := startStream(c)
	if access == nil {
		return
	}
	events, cancel, err := subscribe(ctx, id, 64)
	if err != nil {
		response.Error(c, err)
		return
	}
	defer cancel()
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Writer.Flush()
	tick := time.NewTicker(streamCheckInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if !access.allowed(ctx, true) {
				return
			}
		case event, ok := <-events:
			if !ok || !access.allowed(ctx, false) {
				return
			}
			payload, err := json.Marshal(event)
			if err != nil {
				return
			}
			if _, err := fmt.Fprintf(c.Writer, "event: log\ndata: %s\n\n", payload); err != nil {
				return
			}
			c.Writer.Flush()
			if event.Completed {
				return
			}
		}
	}
}
