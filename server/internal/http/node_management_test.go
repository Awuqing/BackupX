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

func TestNodeManagementAndDirectoryListing(t *testing.T) {
	router, token := setupInstallFlowRouterWithExternalURL(t, "https://master.example.test")
	call := func(method, route, body string, status int) string {
		t.Helper()
		return doAccountRequest(t, router, token, method, "/nodes"+route, body, status).Body.String()
	}
	call("POST", "", "{}", 400)
	call("POST", "", `{"name":"  "}`, 400)
	created := doAccountRequest(t, router, token, "POST", "/nodes", `{"name":"edge"}`, 200)
	var key struct{ Data struct{ Token string } }
	if err := json.Unmarshal(created.Body.Bytes(), &key); err != nil || key.Data.Token == "" || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected one-time access to the node token")
	}
	var inventory struct{ Data []service.NodeSummary }
	body := call("GET", "", "", 200)
	if err := json.Unmarshal([]byte(body), &inventory); err != nil || len(inventory.Data) != 2 || strings.Contains(body, key.Data.Token) {
		t.Fatal("expected local and remote summaries without credentials")
	}
	var local, remote string
	for _, node := range inventory.Data {
		path := fmt.Sprintf("/%d", node.ID)
		if node.IsLocal {
			local = path
		} else if node.Name == "edge" {
			remote = path
		}
	}
	if local == "" || remote == "" {
		t.Fatal("missing local or remote node")
	}
	call("GET", "/999", "", 404)
	call("PUT", "/999", `{"name":"other"}`, 404)
	call("PUT", remote, "{}", 400)
	call("PUT", remote, `{"name":"edge","maxConcurrent":-1}`, 400)
	call("PUT", remote, `{"name":" edge-2 ","maxConcurrent":2,"bandwidthLimit":" 8M ","labels":"prod,, db,prod"}`, 200)
	var detail struct{ Data service.NodeSummary }
	body = call("GET", remote, "", 200)
	if err := json.Unmarshal([]byte(body), &detail); err != nil || detail.Data.Name != "edge-2" || detail.Data.Labels != "prod,db" || detail.Data.MaxConcurrent != 2 || detail.Data.BandwidthLimit != "8M" || strings.Contains(body, key.Data.Token) {
		t.Fatal("node settings were not normalized or exposed a credential")
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "z"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"b", "a"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	list := "/fs/list?path=" + url.QueryEscape(dir)
	var entries struct{ Data []service.DirEntry }
	body = call("GET", local+list, "", 200)
	if err := json.Unmarshal([]byte(body), &entries); err != nil || len(entries.Data) != 3 {
		t.Fatalf("local entries: %s", body)
	}
	rows := entries.Data
	if !rows[0].IsDir || rows[0].Name != "z" || rows[1].Name != "a" || rows[2].Name != "b" || rows[2].Size != 3 {
		t.Fatalf("unexpected order or size: %+v", rows)
	}
	call("GET", local+"/fs/list?path="+url.QueryEscape(filepath.Join(dir, "missing")), "", 400)
	call("GET", remote+list, "", 400)
	call("GET", "/999"+list, "", 404)

	preview := remote + "/install-script-preview"
	call("GET", preview, "", 400)
	call("GET", preview+"?agentVersion=v1.2.3&agentMasterUrl=bad", "", 400)
	script := doAccountRequest(t, router, token, "GET", "/nodes"+preview+"?agentVersion=v1.2.3", "", 200)
	text := script.Body.String()
	if !strings.Contains(text, "master.example.test") || strings.Contains(text, key.Data.Token) || script.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("preview should use configured master URL and omit actual credentials")
	}
}
