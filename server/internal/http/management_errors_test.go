package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"backupx/server/internal/repository"
	"backupx/server/internal/security"
	"backupx/server/internal/service"
	"github.com/gin-gonic/gin"
)

type managementAPI struct {
	router http.Handler
	token  string
}

func newManagementAPI(t *testing.T) managementAPI {
	t.Helper()
	router, auth := newTestHTTPRouter(t)
	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", DisplayName: "Admin", Password: password})
	if err != nil {
		t.Fatal(err)
	}
	return managementAPI{router: router, token: admin.Token}
}

func (api managementAPI) check(t *testing.T, method, route, body string, status int, code string) {
	t.Helper()
	rec := doAccountRequest(t, api.router, api.token, method, route, body, status)
	var envelope struct{ Code string }
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.Code != code {
		t.Fatalf("%s %s: got %s, want %s: %v", method, route, envelope.Code, code, err)
	}
}

func TestHTTPManagementInvalidResourceIDs(t *testing.T) {
	api := newManagementAPI(t)
	for _, route := range []string{
		"GET /storage-targets/bad", "PUT /storage-targets/bad", "DELETE /storage-targets/bad",
		"GET /storage-targets/bad/delete-preview", "PUT /storage-targets/bad/star",
		"POST /storage-targets/bad/test", "POST /storage-targets/bad/test-draft",
		"GET /storage-targets/bad/capacity", "GET /storage-targets/bad/usage",
		"GET /storage-targets/bad/google-drive/profile",
		"GET /backup/tasks/bad", "POST /backup/tasks/bad/retention-preview",
		"PUT /backup/tasks/bad", "PUT /backup/tasks/bad/schedule", "DELETE /backup/tasks/bad",
		"PUT /backup/tasks/bad/toggle", "POST /backup/tasks/bad/run", "POST /backup/tasks/bad/verify",
		"GET /backup/records/bad", "GET /backup/records/bad/logs/stream",
		"GET /backup/records/bad/download", "GET /backup/records/bad/contents",
		"GET /backup/records/bad/restore-sources", "POST /backup/records/bad/restore",
		"DELETE /backup/records/bad", "PUT /backup/records/bad/lock", "POST /backup/records/bad/replicate",
		"POST /backup/records/bad/verify", "GET /restore/records/bad", "GET /restore/records/bad/logs/stream",
		"GET /replication/records/bad", "GET /verify/records/bad", "GET /verify/records/bad/logs/stream",
		"PUT /api-keys/bad/toggle", "DELETE /api-keys/bad",
	} {
		t.Run(route, func(t *testing.T) {
			method, path, _ := strings.Cut(route, " ")
			api.check(t, method, path, "", 400, "INVALID_ID")
		})
	}
}

func TestHTTPManagementStorageAndRecordErrors(t *testing.T) {
	api := newManagementAPI(t)
	const drive = "/storage-targets/google-drive/"
	const badProvider = `{"type":"unavailable","name":"archive","config":{}}`
	const local = `{"type":"local_disk","name":"archive","config":{}}`
	for _, tc := range []struct {
		method, path, body string
		status             int
		code               string
	}{
		{"POST", "/storage-targets", "false", 400, "STORAGE_TARGET_INVALID"},
		{"PUT", "/storage-targets/1", "false", 400, "STORAGE_TARGET_INVALID"},
		{"POST", "/storage-targets", badProvider, 400, "STORAGE_PROVIDER_UNSUPPORTED"},
		{"PUT", "/storage-targets/1", badProvider, 400, "STORAGE_PROVIDER_UNSUPPORTED"},
		{"PUT", "/storage-targets/1", local, 404, "STORAGE_TARGET_NOT_FOUND"},
		{"GET", "/storage-targets/1", "", 404, "STORAGE_TARGET_NOT_FOUND"},
		{"POST", "/storage-targets/1/test", "", 404, "STORAGE_TARGET_NOT_FOUND"},
		{"POST", drive + "auth-url", "false", 400, "STORAGE_GOOGLE_OAUTH_INVALID"},
		{"POST", drive + "auth-url", `{"config":{"folderId":false}}`, 400, "STORAGE_GOOGLE_OAUTH_INVALID"},
		{"POST", drive + "auth-url", `{"config":{"folderId":"folder"}}`, 400, "STORAGE_GOOGLE_OAUTH_INVALID"},
		{"POST", drive + "cancel", "{}", 400, "STORAGE_GOOGLE_OAUTH_INVALID"},
		{"POST", drive + "complete", "{}", 400, "STORAGE_GOOGLE_OAUTH_INVALID"},
		{"GET", drive + "callback", "", 400, "STORAGE_GOOGLE_OAUTH_INVALID"},
		{"POST", "/api-keys", "false", 400, "API_KEY_INVALID"},
		{"POST", "/api-keys", `{"name":" ","role":"viewer"}`, 400, "API_KEY_INVALID"},
		{"PUT", "/api-keys/1/toggle", `{"disabled":true}`, 404, "API_KEY_NOT_FOUND"},
		{"DELETE", "/api-keys/1", "", 404, "API_KEY_NOT_FOUND"},
		{"GET", "/backup/records?taskId=bad", "", 400, "BACKUP_RECORD_FILTER_INVALID"},
		{"GET", "/backup/records?dateFrom=bad", "", 400, "BACKUP_RECORD_FILTER_INVALID"},
		{"GET", "/backup/records?dateTo=bad", "", 400, "BACKUP_RECORD_FILTER_INVALID"},
		{"GET", "/backup/records/page?q=" + strings.Repeat("x", 129), "", 400, "BACKUP_RECORD_FILTER_INVALID"},
		{"GET", "/backup/records/1", "", 404, "BACKUP_RECORD_NOT_FOUND"},
		{"GET", "/backup/records/1/restore-sources", "", 404, "BACKUP_RECORD_NOT_FOUND"},
		{"POST", "/backup/records/1/restore", "false", 400, "INVALID_INPUT"},
		{"POST", "/backup/records/1/restore", "{}", 404, "BACKUP_RECORD_NOT_FOUND"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			api.check(t, tc.method, tc.path, tc.body, tc.status, tc.code)
		})
	}
}

func TestHTTPManagementRestoreUnavailable(t *testing.T) {
	router := gin.New()
	h := NewBackupRecordHandler(nil, nil, nil)
	router.GET("/api/:id/restore-sources", h.RestoreSources)
	router.POST("/api/:id/restore", h.Restore)
	api := managementAPI{router: router}
	api.check(t, "GET", "/1/restore-sources", "", 500, "RESTORE_SERVICE_DISABLED")
	api.check(t, "POST", "/1/restore", "{}", 500, "RESTORE_SERVICE_DISABLED")

	// 下载需要真实的执行服务，才能区分记录不存在和恢复服务未配置。
	db := managementDatabase(t)
	records := repository.NewBackupRecordRepository(db)
	execution := service.NewBackupExecutionService(repository.NewBackupTaskRepository(db), records, repository.NewStorageTargetRepository(db), nil, nil, nil, nil, nil, nil, t.TempDir(), 1, 0, "")
	downloads := NewBackupRecordHandler(service.NewBackupRecordService(records, execution, nil), nil, nil)
	router.GET("/api/:id/download", downloads.Download)
	api.check(t, "GET", "/1/download", "", 404, "BACKUP_RECORD_NOT_FOUND")
}
