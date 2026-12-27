package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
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
	doAccountRequest(t, router, "", "POST", route+"/preview", "{}", 401)
	doAccountRequest(t, router, reader.Token, "POST", route+"/preview", "{}", 403)
	for _, query := range []string{
		"offset=-0", "offset=-1", "offset=28", "offset=", "offset=1&offset=2", "offset=27&days=2", "offset=22",
		"days=0", "days=8", "days=%2B1", "days=9223372036854775808", "days=", "days=1.5", "days=1&days=1", "days=%zz", "days=2;taskId=1",
		"taskId=0", "taskId=%2B1", "taskId=", "taskId=abc", "taskId=-1", "taskId=1&taskId=2", "taskId=9223372036854775808", "taskID=1",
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

func TestTaskCalendarPreviewChecksTaskRuleAndDraft(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	const route = "/backup/tasks/calendar/preview"
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets", fmt.Sprintf(`{"type":"local_disk","name":"test","config":{"basePath":%q}}`, t.TempDir()), 200)
	for _, task := range []string{
		`{"type":"file","name":"files","sourcePath":"/srv","storageTargetId":1,"cronExpr":"@daily","maintenanceWindows":"time=02:00-04:00"}`,
		`{"type":"file","name":"paused","sourcePath":"/srv","storageTargetId":1,"cronExpr":"@daily","enabled":false}`,
		`{"type":"file","name":"manual","sourcePath":"/srv","storageTargetId":1}`,
	} {
		doAccountRequest(t, router, admin.Token, "POST", "/backup/tasks", task, 200)
	}
	for _, tc := range []struct {
		body   string
		status int
		code   string
	}{
		{`{`, 400, "BACKUP_TASK_CALENDAR_INVALID"},
		{`{"kind":"backup","cronExpr":"@daily"}`, 400, "BACKUP_TASK_CALENDAR_INVALID"},
		{`{"taskId":1,"kind":"other","cronExpr":"@daily"}`, 400, "BACKUP_TASK_CALENDAR_INVALID"},
		{`{"taskId":1,"kind":"backup","cronExpr":" "}`, 400, "BACKUP_TASK_CALENDAR_INVALID"},
		{`{"taskId":1,"kind":"backup","cronExpr":"` + strings.Repeat(" ", 65) + `@daily"}`, 400, "BACKUP_TASK_CALENDAR_INVALID"},
		{`{"taskId":1,"kind":"backup","cronExpr":"@daily","offset":27,"days":2}`, 400, "BACKUP_TASK_CALENDAR_INVALID"},
		{`{"taskId":1,"kind":"backup","cronExpr":"@daily","days":0}`, 400, "BACKUP_TASK_CALENDAR_INVALID"},
		{`{"taskId":1,"kind":"backup","cronExpr":"TZ=Bad/Zone @daily"}`, 400, "BACKUP_TASK_INVALID"},
		{`{"taskId":1,"kind":"backup","cronExpr":"0 0 31 2 *"}`, 400, "BACKUP_TASK_INVALID"},
		{`{"taskId":1,"kind":"verify","cronExpr":"@daily"}`, 409, "BACKUP_TASK_CHANGED"},
		{`{"taskId":2,"kind":"backup","cronExpr":"@daily"}`, 409, "BACKUP_TASK_CHANGED"},
		{`{"taskId":3,"kind":"backup","cronExpr":"@daily"}`, 409, "BACKUP_TASK_CHANGED"},
		{`{"taskId":4,"kind":"backup","cronExpr":"@daily"}`, 404, "BACKUP_TASK_NOT_FOUND"},
	} {
		rec := doAccountRequest(t, router, admin.Token, "POST", route, tc.body, tc.status)
		var result struct{ Code string }
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Code != tc.code {
			t.Errorf("preview %q: %s, %v", tc.body, rec.Body, err)
		}
	}
	rec := doAccountRequest(t, router, admin.Token, "POST", route, `{"taskId":1,"kind":"backup","cronExpr":"0 3,12 * * *","offset":1,"days":1}`, 200)
	var result struct{ Data service.TaskCalendar }
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Data.Tasks) != 1 || result.Data.Tasks[0].CronExpr != "0 3,12 * * *" ||
		len(result.Data.Events) != 2 || result.Data.Events[0].OutsideWindow || !result.Data.Events[1].OutsideWindow {
		t.Fatalf("preview: %s, %v", rec.Body, err)
	}
	rec = doAccountRequest(t, router, admin.Token, "POST", route, `{"taskId":1,"kind":"backup","cronExpr":"@every 2h"}`, 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Data.Dates) != 7 || len(result.Data.Events) == 0 ||
		!result.Data.Events[0].At.Equal(result.Data.GeneratedAt.Add(2*time.Hour)) {
		t.Fatalf("interval preview: %s, %v", rec.Body, err)
	}
}
