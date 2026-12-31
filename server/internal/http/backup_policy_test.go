package http

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/service"
)

func TestBackupLockRetentionAndReporting(t *testing.T) {
	router, auth, db := newTestHTTPRouterWithDB(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		return doAccountRequest(t, router, admin.Token, method, path, body, status)
	}
	const storage = "/storage-targets/1"
	request("POST", "/storage-targets", fmt.Sprintf(`{"name":"local","type":"local_disk","config":{"basePath":%q}}`, t.TempDir()), 200)
	for _, want := range []bool{true, false} {
		var state struct{ Data struct{ Starred *bool } }
		rec := request("PUT", storage+"/star", "", 200)
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || state.Data.Starred == nil || *state.Data.Starred != want {
			t.Fatalf("favorite: %s", rec.Body)
		}
	}
	request("GET", storage+"/google-drive/profile", "", 400)
	request("GET", "/storage-targets/999/usage", "", 404)
	request("GET", "/storage-targets/999/capacity", "", 404)
	request("GET", "/storage-targets/999/google-drive/profile", "", 404)
	request("PUT", "/storage-targets/999/star", "", 404)
	request("POST", "/backup/tasks", `{"name":"archive","type":"file","sourcePath":"/source","storageTargetId":1,"enabled":true,"cronExpr":"@daily"}`, 200)
	now := time.Now().UTC()
	for i := range 2 {
		completed := now.Add(-time.Duration(2-i) * time.Hour)
		rec := model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", StartedAt: completed.Add(-time.Minute), CompletedAt: &completed, FileSize: 16, StoragePath: fmt.Sprintf("test/%d.tar", i), Manifest: `{"entries":[{"p":"note.txt","s":16}]}`}
		if err := db.Create(&rec).Error; err != nil {
			t.Fatal(err)
		}
	}
	const record = "/backup/records/1"
	const preview = "/backup/tasks/1/retention-preview"
	request("PUT", record+"/lock", "{", 400)
	request("PUT", "/backup/records/999/lock", `{"locked":true}`, 404)
	request("POST", preview, `{"maxBackups":-1}`, 400)
	request("POST", "/backup/tasks/999/retention-preview", `{}`, 404)
	request("GET", "/backup/records/999/contents", "", 404)
	request("POST", "/backup/records/batch-delete", `{"ids":[]}`, 400)
	for _, lock := range []bool{true, false} {
		rec := request("PUT", record+"/lock", fmt.Sprintf(`{"locked":%t}`, lock), 200)
		var detail struct{ Data struct{ Locked *bool } }
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || detail.Data.Locked == nil || *detail.Data.Locked != lock {
			t.Fatalf("unexpected lock: %s", rec.Body)
		}
		rec = request("POST", preview, `{"retentionDays":0,"maxBackups":1}`, 200)
		var p struct {
			Data struct{ Candidates, Locked, Total int }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Data.Total != 2 {
			t.Fatalf("unexpected preview: %s", rec.Body)
		}
		if lock {
			if p.Data.Locked != 1 || p.Data.Candidates != 0 {
				t.Fatalf("locked backup selected: %+v", p)
			}
			request("DELETE", record, "", 400)
			request("POST", "/backup/records/batch-delete", `{"ids":[1,999]}`, 200)
		} else if p.Data.Candidates != 1 || p.Data.Locked != 0 {
			t.Fatalf("oldest should be eligible: %+v", p)
		}
	}
	if body := request("GET", record+"/contents", "", 200).Body.String(); !strings.Contains(body, "note.txt") {
		t.Fatalf("preview deleted data: %s", body)
	}
	const report = "/reports/compliance"
	request("GET", report+"?days=invalid", "", 400)
	request("GET", report+"/export?risk=bad", "", 400)
	request("GET", report+"/export?days=366", "", 400)
	if body := request("GET", report, "", 200).Body.String(); !strings.Contains(body, "archive") {
		t.Fatal("missing task in compliance report")
	}
	for _, path := range []string{report + "/export?days=2&q=ARCHIVE", "/audit-logs/export"} {
		rec := request("GET", path, "", 200)
		rows, err := csv.NewReader(rec.Body).ReadAll()
		if err != nil || len(rows) < 2 || !strings.Contains(rec.Header().Get("Content-Type"), "text/csv") {
			t.Fatalf("CSV %s: %d rows, %v", path, len(rows), err)
		}
		if path != "/audit-logs/export" && (len(rows) != 2 || rows[1][1] != "archive") {
			t.Fatalf("filtered report: %+v", rows)
		}
	}
}
