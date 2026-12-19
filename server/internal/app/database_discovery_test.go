package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/service"
)

// 模拟节点使用实际 HTTP 接口领取并上报，无需连接数据库客户端或真实节点。
func TestDatabaseDiscoveryWorkflowRemote(t *testing.T) {
	admin := newWorkflowClient(t, t.TempDir(), "/auth/setup")
	var credentials struct{ Token string }
	admin.call("/nodes", map[string]string{"name": "fixture-agent"}, &credentials)
	agent := *admin
	agent.token = credentials.Token
	var heartbeat struct{ NodeID uint }
	agent.call("/agent/heartbeat", map[string]string{"hostname": "fixture.invalid"}, &heartbeat)
	if heartbeat.NodeID == 0 {
		t.Fatal("missing remote node")
	}
	var key service.ApiKeyCreateResult
	admin.call("/api-keys", map[string]any{"name": "discover", "role": "operator", "ttlHours": 24}, &key)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	body := fmt.Sprintf(`{"type":"mysql","host":"db.invalid","port":3306,"user":"fixture","password":" private-fixture ","nodeId":%d}`, heartbeat.NodeID)
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/database/discover", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key.PlainKey)
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); admin.router.ServeHTTP(rec, req) }()
	defer func() { cancel(); <-done }()

	var id uint
	for id == 0 {
		pending, err := admin.commands.ListPendingByNode(ctx, heartbeat.NodeID)
		if err != nil {
			t.Fatal(err)
		}
		if len(pending) > 0 {
			if len(pending) != 1 || pending[0].Type != model.AgentCommandTypeDiscoverDB || pending[0].Payload == "" || strings.Contains(pending[0].Payload, "private-fixture") {
				t.Fatal("unexpected queued payload")
			}
			id = pending[0].ID
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("command not queued")
		case <-done:
			t.Fatalf("request exited early: HTTP %d", rec.Code)
		case <-time.After(10 * time.Millisecond):
		}
	}
	var poll struct{ Command *service.AgentCommandPayload }
	header := agent.call("/agent/commands/poll", map[string]any{}, &poll)
	if header.Get("Cache-Control") != "no-store" || poll.Command == nil || poll.Command.ID != id {
		t.Fatal("invalid poll")
	}
	var connection service.DatabaseDiscoverInput
	if err := json.Unmarshal(poll.Command.Payload, &connection); err != nil || connection.Password != " private-fixture " || connection.Host != "db.invalid" {
		t.Fatal("connection changed before delivery")
	}
	row, err := admin.commands.FindByID(ctx, id)
	if err != nil || row == nil || row.Payload != "" || row.Status != model.AgentCommandStatusDispatched {
		t.Fatal("claim did not clear private parameters")
	}
	report := map[string]any{"success": true, "result": map[string]any{"databases": []string{"orders", "财务"}, "diagnostics": "private-fixture"}}
	agent.call(fmt.Sprintf("/agent/commands/%d/result", id), report, &struct{}{})
	select {
	case <-ctx.Done():
		t.Fatal("discovery did not finish")
	case <-done:
	}
	var reply struct {
		Data service.DatabaseDiscoverResult
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" ||
		strings.Join(reply.Data.Databases, ",") != "orders,财务" || strings.Contains(rec.Body.String(), "private-fixture") {
		t.Fatalf("unexpected discovery response: HTTP %d", rec.Code)
	}
	row, err = admin.commands.FindByID(t.Context(), id)
	if err != nil || row == nil || row.Status != model.AgentCommandStatusSucceeded || row.Payload != "" || strings.Contains(row.Result, "private-fixture") {
		t.Fatal("unexpected stored result")
	}
}

func TestDatabaseDiscoveryWorkflowPermissions(t *testing.T) {
	admin := newWorkflowClient(t, t.TempDir(), "/auth/setup")
	for role, expected := range map[string]int{"viewer": http.StatusForbidden, "operator": http.StatusBadRequest} {
		var key service.ApiKeyCreateResult
		admin.call("/api-keys", map[string]any{"name": "query-" + role, "role": role, "ttlHours": 24}, &key)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/database/discover", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key.PlainKey)
		rec := httptest.NewRecorder()
		admin.router.ServeHTTP(rec, req)
		if rec.Code != expected {
			t.Errorf("%s: got HTTP %d", role, rec.Code)
		}
		if role == "operator" && rec.Header().Get("Cache-Control") != "no-store" {
			t.Error("discovery must not be cached")
		}
	}
}
