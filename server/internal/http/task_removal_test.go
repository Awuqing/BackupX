package http

import (
	"encoding/json"
	"fmt"
	"testing"

	"backupx/server/internal/service"
)

func TestTaskRemovalPreviewAndConfirmation(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, status int) []byte {
		t.Helper()
		return doAccountRequest(t, router, session.Token, method, path, body, status).Body.Bytes()
	}
	const preview = "/backup/tasks/batch/delete-preview"
	doAccountRequest(t, router, "", "POST", preview, `{"ids":[1]}`, 401)
	request("POST", "/storage-targets", fmt.Sprintf(`{"type":"local_disk","name":"test","config":{"basePath":%q}}`, t.TempDir()), 200)
	request("POST", "/backup/tasks", `{"type":"file","name":"files","sourcePath":"/srv","storageTargetId":1}`, 200)
	for _, bad := range []string{`{}`, `{"ids":[1,1]}`, `{"ids":[0]}`} {
		request("POST", preview, bad, 400)
	}
	request("POST", preview, `{"ids":[999]}`, 409)
	var result struct{ Data []service.TaskRemovalPreview }
	if err := json.Unmarshal(request("POST", preview, `{"ids":[1]}`, 200), &result); err != nil || len(result.Data) != 1 || result.Data[0].Revision == "" || result.Data[0].Name != "files" {
		t.Fatalf("preview: %+v, %v", result, err)
	}
	request("DELETE", "/backup/tasks/1?expectedRevision=old", "", 409)
	request("POST", "/backup/tasks/batch/delete", `{"ids":[1],"expectedRevisions":{}}`, 400)
	request("GET", "/backup/tasks/1", "", 200)
	request("POST", "/backup/tasks/batch/delete", fmt.Sprintf(`{"ids":[1],"expectedRevisions":{"1":%q}}`, result.Data[0].Revision), 200)
	request("GET", "/backup/tasks/1", "", 404)
}
