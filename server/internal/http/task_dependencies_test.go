package http

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"backupx/server/internal/service"
)

func TestTaskDependencyUpdatesRejectCyclesWithoutChangingSchedule(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, status int) []byte {
		t.Helper()
		return doAccountRequest(t, router, session.Token, method, path, body, status).Body.Bytes()
	}
	call("POST", "/storage-targets", fmt.Sprintf(`{"name":"local","type":"local_disk","config":{"basePath":%q}}`, t.TempDir()), 200)
	const path = "/backup/tasks"
	draft := func(name, deps string) string {
		return fmt.Sprintf(`{"name":%q,"type":"file","enabled":true,"sourcePath":"/data","storageTargetId":1,"cronExpr":"@daily","dependsOnTaskIds":%s}`, name, deps)
	}
	// 共享上游不是环。A <- B,C <- D，不能再把 D 设为 A 的上游。
	for _, step := range []struct{ name, upstream string }{{"A", "[]"}, {"B", "[1]"}, {"C", "[1]"}, {"D", "[2,3]"}} {
		call("POST", path, draft(step.name, step.upstream), 200)
	}
	call("PUT", path+"/4", draft("D", "[2,3]"), 200)
	for _, deps := range []string{"[1]", "[4]", "[999]"} {
		var result struct{ Code string }
		if err := json.Unmarshal(call("PUT", path+"/1", draft("changed", deps), 400), &result); err != nil || result.Code != "BACKUP_TASK_INVALID" {
			t.Fatalf("unexpected dependency error for %s: %+v", deps, result)
		}
	}
	var original struct{ Data service.BackupTaskDetail }
	if err := json.Unmarshal(call("GET", path+"/1", "", 200), &original); err != nil || original.Data.Name != "A" || len(original.Data.DependsOnTaskIDs) != 0 || original.Data.CronExpr != "@daily" {
		t.Fatalf("failed edit mutated task: %+v", original)
	}
	var leaf struct{ Data service.BackupTaskDetail }
	if err := json.Unmarshal(call("GET", path+"/4", "", 200), &leaf); err != nil || !slices.Equal(leaf.Data.DependsOnTaskIDs, []uint{2, 3}) {
		t.Fatalf("lost valid dependencies: %+v", leaf)
	}
}
