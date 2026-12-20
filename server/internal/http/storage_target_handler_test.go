package http

import (
	"backupx/server/internal/service"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestStorageDraftTestUsesSubmittedPathWithoutSaving(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	payload := func(dir string) string {
		return fmt.Sprintf(`{"type":"local_disk","name":"local","config":{"basePath":%q}}`, dir)
	}
	stored := t.TempDir()
	draft := filepath.Join(t.TempDir(), "draft")
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets", payload(stored), 200)
	const path = "/storage-targets/1"
	read := func() service.StorageTargetDetail {
		res := doAccountRequest(t, router, admin.Token, "GET", path, "", 200)
		var result struct{ Data service.StorageTargetDetail }
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	before := read()
	for _, raw := range []string{`{}`, `{"name":" ","type":" ","config":{}}`} {
		doAccountRequest(t, router, admin.Token, "POST", path+"/test-draft", raw, 400)
	}
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets/123/test-draft", payload(draft), 404)
	doAccountRequest(t, router, admin.Token, "POST", path+"/test-draft", payload(draft), 200)
	if info, err := os.Stat(draft); err != nil || !info.IsDir() {
		t.Fatalf("draft not exercised: %v", err)
	}
	after := read()
	if after.Config["basePath"] != stored || after.LastTestedAt != nil || after.LastTestStatus != "unknown" || !before.UpdatedAt.Equal(after.UpdatedAt) {
		t.Fatal("draft test modified stored configuration or status")
	}
	doAccountRequest(t, router, admin.Token, "POST", path+"/test", "", 200)
	if saved := read(); saved.LastTestedAt == nil || saved.LastTestStatus != "success" {
		t.Fatal("saved configuration test did not persist")
	}
}
