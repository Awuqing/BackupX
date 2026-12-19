package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"github.com/gin-gonic/gin"
)

func TestStreamPermissionRefresh(t *testing.T) {
	checks := 0
	active := true
	access := &streamAccess{check: func(context.Context) (bool, error) { checks++; return active, nil }}
	ctx := t.Context()
	for i := 0; i < 200; i++ {
		if !access.allowed(ctx, false) {
			t.Fatal("unexpected rejection")
		}
	}
	if checks != 1 {
		t.Fatalf("repeated checks %d", checks)
	}
	active = false
	if access.allowed(ctx, true) {
		t.Fatal("inactive session kept alive")
	}
	access.check = func(context.Context) (bool, error) { return true, errors.New("unavailable") }
	if access.allowed(ctx, true) {
		t.Fatal("ignored lookup failure")
	}
}

func TestRecordLogStopsBeforeSendingExpiredEvents(t *testing.T) {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Params = gin.Params{{Key: "id", Value: "7"}}
	c.Set(streamAccessKey, &streamAccess{expires: time.Now().Add(-time.Second), check: func(context.Context) (bool, error) { return true, nil }})
	stopped := false
	streamRecordLogs(c, func(context.Context, uint, int) (<-chan backup.LogEvent, func(), error) {
		ch := make(chan backup.LogEvent, 1)
		ch <- backup.LogEvent{Completed: true}
		return ch, func() { stopped = true }, nil
	})
	if !stopped || rec.Body.Len() != 0 {
		t.Fatal("expired stream emitted data or retained its subscription")
	}
}
