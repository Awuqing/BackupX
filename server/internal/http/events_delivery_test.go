package http

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/service"
	"github.com/gin-gonic/gin"
)

type eventRecorder struct {
	*httptest.ResponseRecorder
	flushed func()
}

func (r *eventRecorder) Flush() {
	r.ResponseRecorder.Flush()
	r.flushed()
}
func TestEventStreamDeliversFirstEventAndUnsubscribes(t *testing.T) {
	events := service.NewEventBroadcaster()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	rec := &eventRecorder{ResponseRecorder: httptest.NewRecorder()}
	count := 0
	rec.flushed = func() {
		count++
		if count == 1 {
			if events.SubscriberCount() != 1 {
				t.Fatal("handshake before subscription")
			}
			if err := events.Publish(ctx, "backup_done", "title", "line1\nline2", nil); err != nil {
				t.Fatal(err)
			}
		} else {
			cancel()
		}
	}
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequestWithContext(ctx, "GET", "/api/events/stream", nil)
	c.Set(streamAccessKey, &streamAccess{check: func(context.Context) (bool, error) { return true, nil }})
	NewEventsHandler(events).Stream(c)
	body := rec.Body.String()
	if events.SubscriberCount() != 0 || count != 2 || !strings.HasPrefix(body, ": connected ") || !strings.Contains(body, "\n\nevent: backup_done\ndata: ") || !strings.Contains(body, `"body":"line1\nline2"`) || !strings.HasSuffix(body, "\n\n") {
		t.Fatalf("unexpected SSE frames or leaked subscription: %q", body)
	}
	if rec.Header().Get("Content-Type") != "text/event-stream" || rec.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatal("event stream buffering enabled")
	}
}
