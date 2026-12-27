package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"backupx/server/internal/service"
)

func TestTaskCalendarAuthenticatesViewersAndChecksQuery(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	const route = "/backup/tasks/calendar"
	doAccountRequest(t, router, "", "GET", route, "", 401)
	doAccountRequest(t, router, admin.Token, "POST", "/users", `{"username":"reader","password":"local-test-only","role":"viewer","displayName":"Reader"}`, 200)
	reader, err := auth.Login(t.Context(), service.LoginInput{Username: "reader", Password: "local-test-only"}, "local")
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"offset=-1", "offset=28", "offset=", "offset=1&offset=2", "offset=27&days=2", "offset=22",
		"days=0", "days=8", "days=", "days=1.5", "days=1&days=1", "days=%zz", "days=2;taskId=1",
		"taskId=0", "taskId=", "taskId=abc", "taskId=-1", "taskId=1&taskId=2", "taskId=9223372036854775808", "taskID=1",
	} {
		rec := doAccountRequest(t, router, reader.Token, "GET", route+"?"+query, "", 400)
		var result struct{ Code string }
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Code != "BACKUP_TASK_CALENDAR_INVALID" {
			t.Errorf("invalid %q: %s, %v", query, rec.Body, err)
		}
	}
	get := func(query string) service.TaskCalendar {
		t.Helper()
		rec := doAccountRequest(t, router, reader.Token, "GET", route+query, "", 200)
		var result struct {
			Code string
			Data service.TaskCalendar
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Code != "OK" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("calendar: %s, %v", rec.Body, err)
		}
		return result.Data
	}
	empty := get("")
	if len(empty.Dates) != 7 || empty.Dates[0] != empty.GeneratedAt.Format(time.DateOnly) || empty.TimeZone == "" || empty.TimeZone == "Local" ||
		empty.Tasks == nil || empty.Events == nil || empty.Issues == nil || empty.Truncated {
		t.Fatalf("default calendar: %+v", empty)
	}
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets", fmt.Sprintf(`{"type":"local_disk","name":"test","config":{"basePath":%q}}`, t.TempDir()), 200)
	doAccountRequest(t, router, admin.Token, "POST", "/backup/tasks", `{"type":"file","name":"files","sourcePath":"/srv/private","storageTargetId":1,"cronExpr":"0 12 * * *","tags":"site"}`, 200)
	doAccountRequest(t, router, admin.Token, "POST", "/backup/tasks", `{"type":"file","name":"manual","sourcePath":"/srv","storageTargetId":1,"enabled":false}`, 200)
	got := get("?days=1&offset=27&taskId=1")
	if len(got.Tasks) != 1 || got.Tasks[0].ID != 1 || got.Tasks[0].UpdatedAt.IsZero() || len(got.Events) != 1 || got.Events[0].At.Hour() != 12 ||
		!slices.Equal(got.Dates, []string{got.GeneratedAt.In(time.Local).AddDate(0, 0, 27).Format(time.DateOnly)}) {
		t.Fatalf("filtered calendar: %+v", got)
	}
	if missing := get("?taskId=9999"); missing.Tasks == nil || len(missing.Tasks) != 0 || len(missing.Events) != 0 {
		t.Fatalf("missing task: %+v", missing)
	}
	rec := doAccountRequest(t, router, reader.Token, "GET", route, "", 200)
	var raw struct {
		Data struct{ Tasks []map[string]any }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw.Data.Tasks) != 2 || raw.Data.Tasks[1]["enabled"] != false {
		t.Fatalf("all calendar tasks: %s, %v", rec.Body, err)
	}
	for _, task := range raw.Data.Tasks {
		for key := range task {
			switch key {
			case "id", "name", "type", "enabled", "cronExpr", "verifyEnabled", "verifyCronExpr", "verifyMode",
				"maintenanceWindows", "nodeId", "nodeName", "nodeLocal", "nodePoolTag", "tags", "updatedAt":
			default:
				t.Errorf("unexpected task field %q", key)
			}
		}
	}
}
