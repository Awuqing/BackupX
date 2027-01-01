package http

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
	"github.com/gin-gonic/gin"
)

func TestHTTPManagementNodeHeartbeat(t *testing.T) {
	router, token := setupInstallFlowRouterWithExternalURL(t, "https://backup.test")
	api := managementAPI{router: router, token: token}
	api.check(t, "POST", "/nodes/batch", "{}", 400, "INVALID_INPUT")
	api.check(t, "POST", "/nodes/batch", `{"names":["same","same"]}`, 400, "NODE_DUPLICATE_NAME")
	api.check(t, "POST", "/nodes/999/rotate-token", "{}", 404, "NODE_NOT_FOUND")
	api.check(t, "POST", "/nodes/999/install-tokens", "false", 400, "INVALID_INPUT")
	api.check(t, "POST", "/nodes/999/install-tokens", "{}", 400, "INSTALL_TOKEN_INVALID")
	api.check(t, "POST", "/nodes/999/install-tokens", `{"agentVersion":"v1.7.0"}`, 404, "NODE_NOT_FOUND")

	rec := doAccountRequest(t, router, token, "POST", "/nodes", `{"name":"worker"}`, 200)
	var created struct{ Data struct{ Token string } }
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.Data.Token == "" {
		t.Fatal("missing node registration")
	}
	heartbeat, err := json.Marshal(map[string]string{
		"token": created.Data.Token, "hostname": "worker.test", "ipAddress": "192.0.2.1",
		"agentVersion": "1.0.0", "os": "linux", "arch": "amd64",
	})
	if err != nil {
		t.Fatal(err)
	}
	agent := managementAPI{router: router}
	agent.check(t, "POST", "/agent/heartbeat", "{}", 400, "INVALID_INPUT")
	agent.check(t, "POST", "/agent/heartbeat", string(heartbeat), 200, "OK")
	rec = doAccountRequest(t, router, token, "GET", "/nodes", "", 200)
	var inventory struct{ Data []service.NodeSummary }
	if err := json.Unmarshal(rec.Body.Bytes(), &inventory); err != nil {
		t.Fatal(err)
	}
	for _, node := range inventory.Data {
		if node.Name != "worker" {
			continue
		}
		if node.Status != model.NodeStatusOnline || node.Hostname != "worker.test" || node.IPAddress != "192.0.2.1" || node.OS != "linux" || node.Arch != "amd64" || node.LastSeen.IsZero() {
			t.Fatal("heartbeat did not update the worker summary")
		}
		return
	}
	t.Fatal("worker absent after heartbeat")
}

func TestHTTPManagementInstallOptions(t *testing.T) {
	db := managementDatabase(t)
	router := gin.New()
	h := NewNodeHandler(nil, nil, nil, nil, "")
	router.POST("/api/nodes/:id/install-tokens", h.CreateInstallToken)
	api := managementAPI{router: router}
	api.check(t, "POST", "/nodes/1/install-tokens", "{}", 503, "INSTALL_TOKEN_DISABLED")

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "https://master.test/api/", nil)
	if requestOrigin(c) != "https://master.test" || resolveMasterURL(c, "") != "https://master.test" {
		t.Fatal("expected HTTPS origin")
	}
	c.Request.Header.Set("Origin", "https://ui.test")
	if requestOrigin(c) != "https://ui.test" || installMasterURL("https://master.test", nil) != "https://master.test" {
		t.Fatal("incorrect fallback origin")
	}
	if h.resolveCurrentUserID(c) != 0 {
		t.Fatal("unexpected user with no account repository")
	}
	h = NewNodeHandler(nil, nil, nil, repository.NewUserRepository(db), "")
	if h.resolveCurrentUserID(c) != 0 {
		t.Fatal("unexpected user with no session")
	}
	c.Set(contextUserSubjectKey, "")
	if h.resolveCurrentUserID(c) != 0 {
		t.Fatal("unexpected user for an empty subject")
	}
}

func TestHTTPManagementInstallErrorsAndExpiry(t *testing.T) {
	db := managementDatabase(t)
	svc := service.NewInstallTokenService(repository.NewAgentInstallTokenRepository(db), repository.NewNodeRepository(db))
	for _, compose := range []bool{false, true} {
		limiter := newIPLimiter(1, time.Minute)
		handler := &InstallHandler{tokenService: svc, limiter: limiter}
		serve := handler.Script
		if compose {
			serve = handler.Compose
		}
		for _, status := range []int{500, 429} {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequestWithContext(ctx, "GET", "/install/pending", nil)
			c.Params = gin.Params{{Key: "token", Value: "pending"}}
			serve(c)
			if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "pending") {
				t.Fatalf("compose=%v: got %d, expected non-cacheable %d", compose, rec.Code, status)
			}
		}
	}

	limiter := newIPLimiter(2, time.Minute)
	now := time.Now()
	limiter.events["stale"] = []time.Time{now.Add(-time.Hour)}
	limiter.events["active"] = []time.Time{now.Add(-time.Hour), now}
	limiter.gc(now)
	if _, ok := limiter.events["stale"]; ok || len(limiter.events) != 1 {
		t.Fatal("expired install request history was not collected")
	}
	if !limiter.allow("active") || limiter.allow("active") {
		t.Fatal("expected exactly one remaining request in the current window")
	}
}
