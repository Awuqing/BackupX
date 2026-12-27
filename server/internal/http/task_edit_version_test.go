package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/service"
)

func TestTaskEditRejectsAStaleCalendarRevision(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	const route = "/backup/tasks/1"
	request := func(method, path, body string, status int) []byte {
		t.Helper()
		return doAccountRequest(t, router, admin.Token, method, path, body, status).Body.Bytes()
	}
	read := func() service.BackupTaskDetail {
		t.Helper()
		var result struct{ Data service.BackupTaskDetail }
		if err := json.Unmarshal(request("GET", route, "", 200), &result); err != nil || result.Data.UpdatedAt.IsZero() {
			t.Fatalf("task detail: %v", err)
		}
		return result.Data
	}
	request("POST", "/storage-targets", fmt.Sprintf(`{"name":"local","type":"local_disk","config":{"basePath":%q}}`, t.TempDir()), 200)
	const draft = `{"name":"site","type":"file","enabled":true,"sourcePath":"/srv","storageTargetId":1,"cronExpr":"@daily"`
	request("POST", "/backup/tasks", draft+"}", 200)
	original := read()
	previous := original.UpdatedAt.Format(time.RFC3339Nano)
	request("PUT", route+"/schedule", fmt.Sprintf(`{"kind":"backup","cronExpr":"0 3 * * *","updatedAt":%q}`, previous), 200)
	current := read()
	conflict := request("PUT", route, draft+fmt.Sprintf(`,"expectedUpdatedAt":%q}`, previous), 409)
	if !strings.Contains(string(conflict), "BACKUP_TASK_CHANGED") {
		t.Fatalf("unexpected conflict: %s", conflict)
	}
	for _, invalid := range []string{`""`, "null", "123", `"not-a-date"`, `"0001-01-01T00:00:00Z"`} {
		request("PUT", route, draft+`,"expectedUpdatedAt":`+invalid+"}", 400)
	}
	if got := read(); got.CronExpr != "0 3 * * *" || !got.UpdatedAt.Equal(current.UpdatedAt) {
		t.Fatalf("rejected edit changed the scheduled task: %s %v", got.CronExpr, got.UpdatedAt)
	}
	request("PUT", route, draft+fmt.Sprintf(`,"expectedUpdatedAt":%q}`, current.UpdatedAt.UTC().Format(time.RFC3339Nano)), 200)
	if got := read(); got.CronExpr != "@daily" || got.UpdatedAt.Equal(current.UpdatedAt) {
		t.Fatalf("current revision not applied: %s %v", got.CronExpr, got.UpdatedAt)
	}
	request("PUT", route, strings.Replace(draft, "@daily", "@weekly", 1)+"}", 200)
	if got := read(); got.CronExpr != "@weekly" {
		t.Fatalf("legacy update: %s", got.CronExpr)
	}
}
