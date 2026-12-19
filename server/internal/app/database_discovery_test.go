package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func TestDatabaseDiscoveryWorkflowPermissions(t *testing.T) {
	admin := newWorkflowClient(t, t.TempDir(), "/auth/setup")
	for role, expected := range map[string]int{"viewer": http.StatusForbidden, "operator": http.StatusBadRequest} {
		var key service.ApiKeyCreateResult
		admin.call("/api-keys", map[string]any{"name": "query-" + role, "role": role, "ttlHours": 24}, &key)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/database/discover", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key.PlainKey)
		rec := httptest.NewRecorder()
		admin.router.ServeHTTP(rec, req)
		if rec.Code != expected {
			t.Errorf("%s: got HTTP %d", role, rec.Code)
		}
		if role == "operator" && rec.Header().Get("Cache-Control") != "no-store" {
			t.Error("discovery must not be cached")
		}
	}
}
