package http

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/service"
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

func TestGoogleDriveAuthorizationUsesAuthenticatedIdentity(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	rec := doAccountRequest(t, router, admin.Token, "POST", "/api-keys", `{"name":"storage","role":"operator","ttlHours":1}`, 200)
	var key struct{ Data service.ApiKeyCreateResult }
	if err := json.Unmarshal(rec.Body.Bytes(), &key); err != nil {
		t.Fatal(err)
	}
	const path = "/storage-targets/google-drive/"
	rec = doAccountRequest(t, router, admin.Token, "POST", path+"auth-url", `{"subject":"api_key:1:storage","name":"backup","config":{"clientId":"fixture","clientSecret":"private-secret"}}`, 200)
	var result struct{ Data struct{ AuthURL string } }
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	authURL, err := url.Parse(result.Data.AuthURL)
	if err != nil || authURL.Query().Get("state") == "" || strings.Contains(rec.Body.String(), "private-secret") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("invalid auth response")
	}
	state := authURL.Query().Get("state")
	rec = doAccountRequest(t, router, key.Data.PlainKey, "POST", path+"complete", fmt.Sprintf(`{"subject":"user:1","state":%q,"code":"fixture"}`, state), 403)
	if !strings.Contains(rec.Body.String(), "SUBJECT_MISMATCH") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("untrusted owner")
	}
	rec = doAccountRequest(t, router, key.Data.PlainKey, "GET", path+"callback?state="+url.QueryEscape(state)+"&code=fixture", "", 403)
	if !strings.Contains(rec.Body.String(), "SUBJECT_MISMATCH") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("untrusted callback owner")
	}
	payload := fmt.Sprintf(`{"state":%q}`, state)
	doAccountRequest(t, router, key.Data.PlainKey, "POST", path+"cancel", payload, 403)
	doAccountRequest(t, router, admin.Token, "POST", path+"cancel", payload, 200)
	doAccountRequest(t, router, admin.Token, "POST", path+"cancel", payload, 400)
	rec = doAccountRequest(t, router, admin.Token, "POST", path+"complete", fmt.Sprintf(`{"state":%q,"code":"fixture"}`, state), 400)
	if !strings.Contains(rec.Body.String(), "STATE_INVALID") {
		t.Fatal("cancelled link can still exchange a code")
	}
	rec = doAccountRequest(t, router, admin.Token, "GET", path+"callback?error=private-error", "", 200)
	if strings.Contains(rec.Body.String(), "private-error") {
		t.Fatal("reflected callback error")
	}
}

func TestStorageDeletionPreviewsAndRechecksReferences(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "/storage-targets/1"
	const preview = endpoint + "/delete-preview"
	doAccountRequest(t, router, "", "GET", preview, "", 401)
	doAccountRequest(t, router, admin.Token, "GET", preview, "", 404)
	dir := t.TempDir()
	body := fmt.Sprintf(`{"type":"local_disk","name":"test","config":{"basePath":%q}}`, dir)
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets", body, 200)
	inspect := func(allowed bool) string {
		t.Helper()
		res := doAccountRequest(t, router, admin.Token, "GET", preview, "", 200)
		var result struct {
			Data struct {
				CanDelete bool
				TaskCount int
				UpdatedAt string
			}
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || result.Data.CanDelete != allowed || (result.Data.TaskCount == 0) != allowed || result.Data.UpdatedAt == "" {
			t.Fatalf("unexpected preview: %+v %v", result, err)
		}
		if res.Header().Get("Cache-Control") != "no-store" || strings.Contains(res.Body.String(), dir) {
			t.Fatal("preview cached or exposed config")
		}
		return url.QueryEscape(result.Data.UpdatedAt)
	}
	before := inspect(true)
	for _, revision := range []string{"", "invalid", before + "&expectedUpdatedAt=" + before} {
		doAccountRequest(t, router, admin.Token, "DELETE", endpoint+"?expectedUpdatedAt="+revision, "", 400)
	}
	doAccountRequest(t, router, admin.Token, "PUT", endpoint, strings.Replace(body, `"test"`, `"edited","enabled":true`, 1), 200)
	doAccountRequest(t, router, admin.Token, "DELETE", endpoint+"?expectedUpdatedAt="+before, "", 409)
	reviewed := inspect(true)
	doAccountRequest(t, router, admin.Token, "POST", "/backup/tasks", `{"type":"file","name":"files","sourcePath":"/srv","storageTargetId":1}`, 200)
	inspect(false)
	doAccountRequest(t, router, admin.Token, "DELETE", endpoint+"?expectedUpdatedAt="+reviewed, "", 409)
	doAccountRequest(t, router, admin.Token, "DELETE", endpoint, "", 409)
	doAccountRequest(t, router, admin.Token, "DELETE", "/backup/tasks/1", "", 200)
	doAccountRequest(t, router, admin.Token, "DELETE", endpoint+"?expectedUpdatedAt="+inspect(true), "", 200)
	doAccountRequest(t, router, admin.Token, "GET", preview, "", 404)
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("removing the configuration affected the directory")
	}
}

func TestStorageInventoryAllowsSeparateCapacityRequests(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	doAccountRequest(t, router, admin.Token, "POST", "/storage-targets", fmt.Sprintf(`{"name":"disk","type":"local_disk","config":{"basePath":%q}}`, dir), 200)
	read := func(query string) string {
		t.Helper()
		return doAccountRequest(t, router, admin.Token, "GET", "/storage-targets"+query, "", 200).Body.String()
	}
	if strings.Contains(read(""), `"recorded"`) {
		t.Fatal("plain list includes usage")
	}
	metadata := read("?includeUsage=true")
	if !strings.Contains(metadata, `"recorded":{`) || !strings.Contains(metadata, `"replicaBytes":0`) || strings.Contains(metadata, dir) {
		t.Fatal("missing local usage or exposure of path")
	}
	if capacity := read("/1/capacity"); strings.Contains(capacity, "recordCount") || !strings.Contains(capacity, "diskUsage") {
		t.Fatal("expected capacity only")
	}
	if usage := read("/1/usage"); !strings.Contains(usage, "recordCount") || !strings.Contains(usage, "diskUsage") {
		t.Fatal("incomplete legacy usage response")
	}
}
