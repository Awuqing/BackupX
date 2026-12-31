package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

func requireAgentFlowError(t *testing.T, err error, code string) *apperror.AppError {
	t.Helper()
	var got *apperror.AppError
	if !errors.As(err, &got) || got.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
	return got
}

// 在等待结果前同步模拟节点领取、回执，不依赖定时器轮询或后台 goroutine。
type directoryAgent struct {
	*AgentService
	t       *testing.T
	node    *model.Node
	path    string
	reply   AgentCommandResult
	waitErr error
}

func (r *directoryAgent) WaitForCommandResult(ctx context.Context, id uint, timeout time.Duration) (*model.AgentCommand, error) {
	r.t.Helper()
	cmd, err := r.PollCommand(ctx, r.node)
	if err != nil || cmd == nil || cmd.ID != id || cmd.Type != model.AgentCommandTypeListDir || timeout != 15*time.Second {
		r.t.Fatalf("directory poll cmd=%+v timeout=%s err=%v", cmd, timeout, err)
	}
	var payload struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(cmd.Payload, &payload); err != nil || payload.Path != r.path {
		r.t.Fatalf("remote path = %q, want %q, err=%v", payload.Path, r.path, err)
	}
	if r.waitErr != nil {
		return nil, r.waitErr
	}
	if err := r.SubmitCommandResult(ctx, r.node, id, r.reply); err != nil {
		r.t.Fatal(err)
	}
	return r.AgentService.WaitForCommandResult(ctx, id, time.Second)
}

func TestAgentDirectoryRPC(t *testing.T) {
	svc, db, _, _, owner, other := newAgentServicePoolTestHarness(t)
	nodes := NewNodeService(svc.nodeRepo, "test")
	ctx := t.Context()
	_, err := nodes.ListDirectory(ctx, owner.ID, "/")
	requireAgentFlowError(t, err, "NODE_REMOTE_FS_NOT_SUPPORTED")
	rpc := &directoryAgent{AgentService: svc, node: owner, t: t, path: "/",
		reply: AgentCommandResult{Success: true, Result: json.RawMessage(`{"entries":[{"name":"docs","path":"/docs","isDir":true},{"name":"report","path":"/report","size":42}]}`)}}
	nodes.SetAgentRPC(rpc)
	if err := db.Model(other).Update("status", model.NodeStatusOffline).Error; err != nil {
		t.Fatal(err)
	}
	_, err = nodes.ListDirectory(ctx, other.ID, "/")
	requireAgentFlowError(t, err, "NODE_OFFLINE")
	if command, err := svc.PollCommand(ctx, other); err != nil || command != nil {
		t.Fatalf("offline node received %+v, err=%v", command, err)
	}
	entries, err := nodes.ListDirectory(ctx, owner.ID, "  ")
	if err != nil || len(entries) != 2 || entries[0] != (DirEntry{Name: "docs", Path: "/docs", IsDir: true}) || entries[1] != (DirEntry{Name: "report", Path: "/report", Size: 42}) {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	rpc.path = "/docs"
	for _, msg := range []string{"volume unavailable", ""} {
		rpc.reply = AgentCommandResult{ErrorMessage: msg}
		_, err = nodes.ListDirectory(ctx, owner.ID, rpc.path)
		appErr := requireAgentFlowError(t, err, "NODE_FS_READ_ERROR")
		if msg == "" {
			msg = "command status: " + model.AgentCommandStatusFailed
		}
		if !strings.Contains(appErr.Message, msg) {
			t.Errorf("missing reason in %q", appErr.Message)
		}
	}
	rpc.reply = AgentCommandResult{Success: true, Result: json.RawMessage(`{"entries":"invalid"}`)}
	_, err = nodes.ListDirectory(ctx, owner.ID, rpc.path)
	requireAgentFlowError(t, err, "AGENT_RESULT_INVALID")
	rpc.waitErr = context.Canceled
	if _, err := nodes.ListDirectory(ctx, owner.ID, rpc.path); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait cancellation lost: %v", err)
	}
	_, err = nodes.remoteListDirectory(ctx, &model.Node{Status: model.NodeStatusOnline}, "/")
	requireAgentFlowError(t, err, "AGENT_COMMAND_ENQUEUE_FAILED")
}

func TestAgentDirectoryLocalNode(t *testing.T) {
	svc, db, _, _, owner, _ := newAgentServicePoolTestHarness(t)
	nodes := NewNodeService(svc.nodeRepo, "test")
	ctx := t.Context()
	if err := db.Model(owner).Update("is_local", true).Error; err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "z"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"b", "a"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("123"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := nodes.ListDirectory(ctx, owner.ID, root)
	if err != nil || len(entries) != 3 || !entries[0].IsDir || entries[0].Name != "z" || entries[1] != (DirEntry{Name: "a", Path: filepath.Join(root, "a"), Size: 3}) || entries[2].Name != "b" {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	_, err = nodes.ListDirectory(ctx, owner.ID, filepath.Join(root, "missing"))
	requireAgentFlowError(t, err, "NODE_FS_READ_ERROR")
	_, err = nodes.ListDirectory(ctx, 999, root)
	requireAgentFlowError(t, err, "NODE_NOT_FOUND")
	err = nodes.Heartbeat(ctx, owner.Token, "host", "", "", "", "")
	requireAgentFlowError(t, err, "NODE_INVALID_TOKEN")
	_, err = svc.AuthenticatedNode(ctx, owner.Token)
	requireAgentFlowError(t, err, "NODE_INVALID_TOKEN")
}

func TestAgentNodeSettingsSurviveHeartbeat(t *testing.T) {
	svc, _, _, _, owner, _ := newAgentServicePoolTestHarness(t)
	nodes := NewNodeService(svc.nodeRepo, "test")
	ctx := t.Context()
	_, err := nodes.Update(ctx, 999, NodeUpdateInput{Name: "missing"})
	requireAgentFlowError(t, err, "NODE_NOT_FOUND")
	for _, input := range []NodeUpdateInput{{Name: "   "}, {Name: "worker", MaxConcurrent: -1}} {
		_, err := nodes.Update(ctx, owner.ID, input)
		requireAgentFlowError(t, err, "NODE_INVALID")
	}
	settings, err := nodes.Update(ctx, owner.ID, NodeUpdateInput{Name: " worker ", MaxConcurrent: 3, BandwidthLimit: " 2M ", Labels: " db, ,prod, db,stage,prod "})
	if err != nil || settings == nil || settings.Name != "worker" || settings.Labels != "db,prod,stage" || settings.BandwidthLimit != "2M" {
		t.Fatalf("settings=%+v err=%v", settings, err)
	}
	if err := nodes.Heartbeat(ctx, owner.Token, "agent", "192.0.2.1", "1.2.3", " ", ""); err != nil {
		t.Fatal(err)
	}
	got, err := svc.AuthenticatedNode(ctx, owner.Token)
	if err != nil || got == nil || got.MaxConcurrent != 3 || got.Labels != settings.Labels || got.Name != settings.Name || got.BandwidthLimit != "2M" || got.AgentVer != "1.2.3" || got.Hostname != "agent" || got.IPAddress != "192.0.2.1" || got.OS != runtime.GOOS || got.Arch != runtime.GOARCH || got.LastSeen.Before(owner.LastSeen) {
		t.Fatalf("heartbeat metadata or settings changed unexpectedly: %v", err)
	}
}
