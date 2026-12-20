package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backupx/server/internal/backup"
	"github.com/gin-gonic/gin"
)

func TestRecordLogStreamReplaysOnceAndCloses(t *testing.T) {
	hub := backup.NewLogHub()
	for i := 0; i < 130; i++ {
		hub.Append(7, "info", "history")
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Params = gin.Params{{Key: "id", Value: "7"}}
	c.Set(streamAccessKey, &streamAccess{check: func(context.Context) (bool, error) { return true, nil }})
	cancelled := false
	streamRecordLogs(c, func(_ context.Context, id uint, buffer int) (<-chan backup.LogEvent, func(), error) {
		ch, cancel := hub.Subscribe(id, buffer)
		hub.Append(id, "info", "new")
		hub.Complete(id, "success")
		return ch, func() { cancel(); cancelled = true }, nil
	})
	body := rec.Body.String()
	if !cancelled || !rec.Flushed || rec.Header().Get("Content-Type") != "text/event-stream" ||
		strings.Count(body, "history") != 130 || strings.Count(body, "event: log\n") != 132 || strings.Count(body, "\"completed\":true") != 1 {
		t.Fatalf("unexpected log stream: events=%d cancelled=%v", strings.Count(body, "event: log"), cancelled)
	}
}
