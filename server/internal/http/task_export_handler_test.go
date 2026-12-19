package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func TestTaskImportPreviewDoesNotCreateTasksOrAcceptCredentials(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, status int) []byte {
		t.Helper()
		return doAccountRequest(t, router, session.Token, method, path, body, status).Body.Bytes()
	}
	const preview = "/backup/tasks/import-preview"
	doAccountRequest(t, router, "", "POST", preview, `{}`, 401)
	request("POST", "/storage-targets", fmt.Sprintf(`{"type":"local_disk","name":"local","config":{"basePath":%q}}`, t.TempDir()), 200)
	const rows = `"version":"v2","tasks":[{"name":"db","enabled":true,"type":"mysql","dbHost":"host","dbName":"orders","dbUser":"backup","dbPort":3306,"storageTargetNames":["local"]}]`
	const passwords = `"databasePasswords":{"db":"test-only-secret"}`
	request("POST", preview, "{"+rows+","+passwords+"}", 400)
	body := request("POST", preview, "{"+rows+"}", 200)
	var result struct{ Data []service.ImportResult }
	if err := json.Unmarshal(body, &result); err != nil || len(result.Data) != 1 || !result.Data[0].NeedsPassword || !result.Data[0].Success {
		t.Fatalf("preview: %v %s", err, body)
	}
	request("GET", "/backup/tasks/1", "", 404)
	body = request("POST", "/backup/tasks/import", `{"pauseOnImport":true,`+rows+","+passwords+"}", 200)
	if strings.Contains(string(body), "test-only-secret") {
		t.Fatal("credential echoed in import response")
	}
	export := request("GET", "/backup/tasks/export?ids=1", "", 200)
	var payload service.ExportPayload
	if err := json.Unmarshal(export, &payload); err != nil || strings.Contains(string(export), "test-only-secret") || len(payload.Tasks) != 1 || payload.Tasks[0].Enabled {
		t.Fatalf("secret leaked or paused task not created: %v", err)
	}
}

func TestTransferRejectsAmbiguousExportsAndOversizedImports(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"ids=", "ids=x", "ids=1,x", "ids=1&ids=2", "ids=0", "ids=1,"} {
		doAccountRequest(t, router, session.Token, "GET", "/backup/tasks/export?"+suffix, "", 400)
	}
	doAccountRequest(t, router, session.Token, "GET", "/backup/tasks/export", "", 200)
	doAccountRequest(t, router, session.Token, "POST", "/backup/tasks/import", strings.Repeat(" ", (1<<20)+1), 413)
}
