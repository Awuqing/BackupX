package http

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"backupx/server/internal/repository"
	"backupx/server/internal/service"
)

func TestNodeRemovalPreview(t *testing.T) {
	router, token := setupInstallFlowRouter(t)
	call := func(method, route, payload string, status int) string {
		t.Helper()
		rec := doAccountRequest(t, router, token, method, route, payload, status)
		if strings.HasSuffix(route, "delete-preview") && rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable preview")
		}
		return rec.Body.String()
	}
	call("GET", "/nodes/0/delete-preview", "", 400)
	call("DELETE", "/nodes/invalid", "", 400)
	created := call("POST", "/nodes/batch", `{"names":["edge-a"]}`, 200)
	var nodes struct{ Data []service.NodeCreateResult }
	if err := json.Unmarshal([]byte(created), &nodes); err != nil || len(nodes.Data) != 1 {
		t.Fatalf("create: %v", err)
	}
	path := "/nodes/" + strconv.Itoa(int(nodes.Data[0].ID))
	var preview struct{ Data repository.NodeReferences }
	body := call("GET", path+"/delete-preview", "", 200)
	if err := json.Unmarshal([]byte(body), &preview); err != nil || !preview.Data.CanDelete || preview.Data.Name != "edge-a" || preview.Data.ID != nodes.Data[0].ID || strings.Contains(strings.ToLower(body), "token") {
		t.Fatalf("unexpected preview: %+v %v", preview.Data, err)
	}
	call("DELETE", path+"?expectedName=old-name", "", 409)
	call("GET", path+"/delete-preview", "", 200)
	call("DELETE", path+"?expectedName=edge-a", "", 200)
	call("GET", path+"/delete-preview", "", 404)
}
