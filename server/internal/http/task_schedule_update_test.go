package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/repository"
	"backupx/server/internal/service"
)

func TestUpdateTaskSchedulePermissionsRevisionsAndAudit(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	key := func(role string) string {
		t.Helper()
		rec := doAccountRequest(t, router, admin.Token, "POST", "/api-keys", fmt.Sprintf(`{"name":%q,"role":%q,"ttlHours":1}`, role, role), 200)
		var reply struct{ Data service.ApiKeyCreateResult }
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
			t.Fatal(err)
		}
		return reply.Data.PlainKey
	}
	operator, viewer := key("operator"), key("viewer")
	const route = "/backup/tasks/1/schedule"
	doAccountRequest(t, router, "", "PUT", route, "{}", 401)
	doAccountRequest(t, router, viewer, "PUT", route, "{}", 403)
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets", fmt.Sprintf(`{"type":"local_disk","name":"test","config":{"basePath":%q}}`, t.TempDir()), 200)
	for _, task := range []string{
		`{"type":"file","name":"files","sourcePath":"/srv/private","storageTargetId":1,"cronExpr":"@daily","verifyEnabled":true,"verifyCronExpr":"@every 2h"}`,
		`{"type":"file","name":"paused","sourcePath":"/srv","storageTargetId":1,"cronExpr":"@daily","enabled":false}`,
		`{"type":"file","name":"manual","sourcePath":"/srv","storageTargetId":1}`,
	} {
		doAccountRequest(t, router, admin.Token, "POST", "/backup/tasks", task, 200)
	}
	list := func() []repository.CalendarTask {
		t.Helper()
		rec := doAccountRequest(t, router, viewer, "GET", "/backup/tasks/calendar", "", 200)
		var reply struct{ Data service.TaskCalendar }
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || len(reply.Data.Tasks) != 3 {
			t.Fatalf("calendar: %v", err)
		}
		return reply.Data.Tasks
	}
	tasks := list()
	input := func(kind, expr string, task repository.CalendarTask) string {
		return fmt.Sprintf(`{"kind":%q,"cronExpr":%q,"updatedAt":%q}`, kind, expr, task.UpdatedAt.Format(time.RFC3339Nano))
	}
	valid := input("backup", " 0 2 * * * ", tasks[0])
	for _, bad := range []string{
		`{}`, `{"kind":"backup","cronExpr":"@daily"}`, `{"kind":"backup","cronExpr":"@daily","updatedAt":"invalid"}`,
		valid + "{}", valid[:len(valid)-1] + `,"kind":"verify"}`, valid[:len(valid)-1] + `,"sourcePath":"/change"}`,
		input("other", "@monthly", tasks[0]), input("verify", " ", tasks[0]), input("backup", strings.Repeat(" ", 65)+"@daily", tasks[0]),
		input("backup", "0 0 30 2 *", tasks[0]), input("verify", "TZ=Bad/Zone @daily", tasks[0]),
	} {
		doAccountRequest(t, router, operator, "PUT", route, bad, 400)
	}
	doAccountRequest(t, router, operator, "PUT", "/backup/tasks/0/schedule", valid, 400)
	doAccountRequest(t, router, operator, "PUT", "/backup/tasks/99/schedule", valid, 404)
	for _, task := range tasks[1:] {
		for _, kind := range []string{"backup", "verify"} {
			path := fmt.Sprintf("/backup/tasks/%d/schedule", task.ID)
			rec := doAccountRequest(t, router, operator, "PUT", path, input(kind, "@hourly", task), 409)
			if !strings.Contains(rec.Body.String(), "BACKUP_TASK_CHANGED") {
				t.Errorf("unexpected conflict: %s", rec.Body)
			}
		}
	}
	rec := doAccountRequest(t, router, operator, "PUT", route, valid, 200)
	var reply struct{ Data map[string]any }
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || len(reply.Data) != 3 ||
		reply.Data["taskId"] != float64(1) || reply.Data["kind"] != "backup" || reply.Data["cronExpr"] != "0 2 * * *" {
		t.Fatalf("update response: %v, %s", err, rec.Body)
	}
	after := list()[0]
	if after.CronExpr != "0 2 * * *" || after.VerifyCronExpr != tasks[0].VerifyCronExpr || !after.UpdatedAt.After(tasks[0].UpdatedAt) {
		t.Fatalf("bad calendar after update: %+v", after)
	}
	doAccountRequest(t, router, operator, "PUT", route, valid, 409)
	doAccountRequest(t, router, operator, "PUT", route, input("backup", after.CronExpr, after), 200)
	doAccountRequest(t, router, admin.Token, "PUT", route, input("verify", "@weekly", after), 200)
	if final := list()[0]; final.CronExpr != after.CronExpr || final.VerifyCronExpr != "@weekly" {
		t.Fatalf("verification changed backup: %+v", final)
	}
	audit := doAccountRequest(t, router, admin.Token, "GET", "/audit-logs?category=backup_task&action=update&targetId=1", "", 200)
	var logs struct{ Data repository.AuditLogListResult }
	if err := json.Unmarshal(audit.Body.Bytes(), &logs); err != nil || logs.Data.Total != 2 || strings.Contains(audit.Body.String(), "/srv/private") ||
		!strings.Contains(audit.Body.String(), "0 2 * * *") || !strings.Contains(audit.Body.String(), "@weekly") {
		t.Fatalf("audit of successful changes: %v, %s", err, audit.Body)
	}
}
