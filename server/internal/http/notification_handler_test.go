package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

type syncAuditRunner struct{}

func (syncAuditRunner) Go(fn func(context.Context)) bool {
	fn(context.Background())
	return true
}

func TestNotificationAuditExcludesChannelDetails(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+session.Token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "private-marker") {
			t.Fatalf("unexpected status or sensitive response from %s: %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	request(http.MethodPost, "notifications", `{"name":"ops","type":"webhook","enabled":false,"eventTypes":["restore_failed"],"config":{"url":"https://example.invalid/private-marker","secret":"private-marker"}}`)
	request(http.MethodPut, "notifications/1", `{"name":"alerts","type":"webhook","enabled":false,"config":{"url":"********","secret":"********"}}`)
	request(http.MethodDelete, "notifications/1", "")
	logs := request(http.MethodGet, "audit-logs?category=notification&targetId=1&username=admin", "")
	if !strings.Contains(logs, `"userId":1`) || !strings.Contains(logs, `"username":"admin"`) {
		t.Fatal("audit actor must include the username and the numeric account ID")
	}
	for _, action := range []string{"create", "update", "delete"} {
		if !strings.Contains(logs, `"action":"`+action+`"`) {
			t.Fatalf("missing %s event", action)
		}
	}
}
