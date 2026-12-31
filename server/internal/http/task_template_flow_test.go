package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func TestTaskTemplateLifecycleAndPartialApply(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, status int) []byte {
		t.Helper()
		return doAccountRequest(t, router, admin.Token, method, path, body, status).Body.Bytes()
	}
	request("POST", "/storage-targets", fmt.Sprintf(`{"name":"local","type":"local_disk","config":{"basePath":%q}}`, t.TempDir()), 200)
	const base = "/task-templates"
	const draft = `{"name":"sites","payload":{"name":"site","type":"file","enabled":true,"sourcePath":"/source","storageTargetId":1,"cronExpr":"@daily"}}`
	request("POST", base, "{", 400)
	var tpl struct{ Data service.TaskTemplateDetail }
	if err := json.Unmarshal(request("POST", base, draft, 200), &tpl); err != nil || tpl.Data.ID == 0 || tpl.Data.CreatedBy != "admin" || tpl.Data.TaskType != "file" {
		t.Fatalf("template: %+v %v", tpl.Data, err)
	}
	request("POST", base, draft, 409)
	route := fmt.Sprintf("%s/%d", base, tpl.Data.ID)
	var templates struct{ Data []service.TaskTemplateSummary }
	if err := json.Unmarshal(request("GET", base, "", 200), &templates); err != nil || len(templates.Data) != 1 || templates.Data[0].ID != tpl.Data.ID {
		t.Fatal("missing template in catalogue")
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		request(method, base+"/invalid", draft, 400)
		request(method, base+"/999", draft, 404)
	}
	request("PUT", route, "{", 400)
	request("POST", route+"/apply", "{}", 400)
	request("POST", base+"/invalid/apply", "{}", 400)
	updated := strings.Replace(draft, "sites", "renamed", 1)
	request("PUT", route, updated, 200)
	if err := json.Unmarshal(request("GET", route, "", 200), &tpl); err != nil || tpl.Data.Name != "renamed" {
		t.Fatal("template update not persisted")
	}
	const batch = `{"variables":[{"name":"web","sourcePath":"/web"},{"name":" " }]}`
	request("POST", route+"/apply", `{"expectedUpdatedAt":"stale",`+batch[1:], 409)
	var applied struct {
		Data []service.TaskTemplateApplyResult
	}
	if err := json.Unmarshal(request("POST", route+"/apply", batch, 200), &applied); err != nil || len(applied.Data) != 2 {
		t.Fatalf("batch: %v %+v", err, applied)
	}
	ok, bad := applied.Data[0], applied.Data[1]
	if !ok.Success || ok.TaskID == 0 || bad.Success || bad.Error == "" {
		t.Fatalf("invalid row outcomes: %+v", applied)
	}
	request("DELETE", route, "", 200)
	request("GET", route, "", 404)
	task := fmt.Sprintf("/backup/tasks/%d", ok.TaskID)
	var detail struct{ Data service.BackupTaskDetail }
	if err := json.Unmarshal(request("GET", task, "", 200), &detail); err != nil || detail.Data.Name != "web" || detail.Data.SourcePath != "/web" || !detail.Data.Enabled {
		t.Fatalf("applied task: %v %+v", err, detail.Data)
	}
	request("PUT", task+"/toggle", "{", 400)
	request("PUT", "/backup/tasks/999/toggle", "{}", 404)
	for _, step := range []struct {
		input   string
		enabled bool
	}{{`{"enabled":false}`, false}, {`{"enabled":false}`, false}, {"", true}} {
		request("PUT", task+"/toggle", step.input, 200)
		var result struct{ Data struct{ Enabled *bool } }
		if err := json.Unmarshal(request("GET", task, "", 200), &result); err != nil || result.Data.Enabled == nil || *result.Data.Enabled != step.enabled {
			t.Fatalf("toggle %q did not persist %t", step.input, step.enabled)
		}
	}
}
