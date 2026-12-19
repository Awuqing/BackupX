package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func TestOperationPagesPreserveLegacyLists(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(context.Background(), service.SetupInput{Username: "ops", Password: "password-123", DisplayName: "Operator"})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"restore", "verify", "replication"} {
		t.Run(kind, func(t *testing.T) {
			request := func(path string, authorized bool, want int) *httptest.ResponseRecorder {
				t.Helper()
				req := httptest.NewRequest(http.MethodGet, "/api/"+kind+"/records"+path, nil)
				if authorized {
					req.Header.Set("Authorization", "Bearer "+session.Token)
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				if rec.Code != want {
					t.Fatalf("%s: got %d, want %d: %s", path, rec.Code, want, rec.Body.String())
				}
				return rec
			}
			request("/page", false, http.StatusUnauthorized)
			for _, param := range []string{"page=0", "page=x", "pageSize=-1", "pageSize=101", "status=invalid", "taskId=0", "backupRecordId=0", "dateTo=x", "dateFrom=2026-03-03T00:00:00Z&dateTo=2026-03-01T00:00:00Z"} {
				request("/page?"+param, true, http.StatusBadRequest)
			}
			if kind == "replication" {
				request("/page?destTargetId=0", true, http.StatusBadRequest)
			}
			if kind == "restore" {
				request("/page?nodeId=0", true, http.StatusOK)
			}
			rec := request("/page?status=failed&page=20&taskId=1&backupRecordId=2", true, http.StatusOK)
			var envelope struct {
				Data service.RecordPage[json.RawMessage]
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			data := envelope.Data
			if data.Page != 1 || data.PageSize != 20 || data.Total != 0 || data.Items == nil || data.Counts == nil {
				t.Fatalf("empty page: %+v", data)
			}
			rec = request("", true, http.StatusOK)
			var legacy struct{ Data []json.RawMessage }
			if err := json.Unmarshal(rec.Body.Bytes(), &legacy); err != nil || legacy.Data == nil {
				t.Fatalf("legacy response changed: %v %s", err, rec.Body.String())
			}
		})
	}
}

func TestRejectMalformedManualVerification(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(context.Background(), service.SetupInput{Username: "ops", Password: "password-123", DisplayName: "Operator"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/backup/tasks/1/verify", "/api/backup/records/1/verify"} {
		for _, body := range []string{`{"mode":`, `{"mode":false}`} {
			request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			request.Header.Set("Authorization", "Bearer "+session.Token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, request)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "VERIFY_REQUEST_INVALID") {
				t.Fatalf("unexpected verification response: %d %s", rec.Code, rec.Body.String())
			}
		}
	}
}
