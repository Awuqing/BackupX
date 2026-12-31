package http

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	"backupx/server/internal/storage/rclone"
	"github.com/gin-gonic/gin"
)

// Real repositories and a temporary Master-local disk. No network listener is needed.
type agentFlow struct {
	handler   *AgentHandler
	records   repository.BackupRecordRepository
	restores  repository.RestoreRecordRepository
	commands  repository.AgentCommandRepository
	backupKey string
}

const flowToken = "edge-node-fixture"
const invalidFlowID = -1

func newAgentFlow(t *testing.T) *agentFlow {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := database.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "flow.db")}, nil)
	check(err)
	raw, err := db.DB()
	check(err)
	t.Cleanup(func() { _ = raw.Close() })
	ctx := t.Context()
	nodes := repository.NewNodeRepository(db)
	tasks := repository.NewBackupTaskRepository(db)
	records := repository.NewBackupRecordRepository(db)
	targets := repository.NewStorageTargetRepository(db)
	commands := repository.NewAgentCommandRepository(db)
	restores := repository.NewRestoreRecordRepository(db)
	cipher := codec.NewConfigCipher("agent-flow-test")
	encrypted, err := cipher.EncryptJSON(map[string]any{"basePath": t.TempDir(), "masterRelay": true})
	check(err)
	check(nodes.Create(ctx, &model.Node{ID: 1, Name: "edge", Token: flowToken, Status: model.NodeStatusOnline}))
	check(targets.Create(ctx, &model.StorageTarget{ID: 1, Name: "vault", Type: storage.TypeLocalDisk, Enabled: true, ConfigCiphertext: encrypted}))
	check(tasks.Create(ctx, &model.BackupTask{ID: 1, Name: "docs", Type: "file", NodeID: 1, SourcePath: t.TempDir(), Enabled: true, StorageTargetID: 1, Compression: "none"}))
	start := time.Now().UTC()
	check(records.Create(ctx, &model.BackupRecord{ID: 1, TaskID: 1, StorageTargetID: 1, NodeID: 1, Status: model.BackupRecordStatusRunning, StartedAt: start}))
	registry := storage.NewRegistry(rclone.NewLocalDiskFactory())
	agent := service.NewAgentService(nodes, tasks, records, targets, commands, cipher, registry)
	agent.SetRestoreRepository(restores)
	restore := service.NewRestoreService(restores, records, repository.NewReplicationRecordRepository(db), tasks, targets, nodes, registry, nil, nil, cipher, agent, t.TempDir(), 1)
	return &agentFlow{
		handler: NewAgentHandler(agent, service.NewNodeService(nodes, "test"), restore), records: records, restores: restores, commands: commands,
		backupKey: backup.BuildRecordStorageKey("file", start, 1, "docs.tar"),
	}
}

func (f *agentFlow) request(t *testing.T, call gin.HandlerFunc, id, query, body string, want int, edit ...func(*gin.Context)) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/agent/test"+query, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Request.Header.Set("X-Agent-Token", flowToken)
	c.Params = gin.Params{{Key: "id", Value: id}, {Key: "targetId", Value: "1"}}
	for _, apply := range edit {
		apply(c)
	}
	call(c)
	if want == invalidFlowID {
		if w.Code != http.StatusBadRequest && w.Code != http.StatusInternalServerError {
			t.Fatalf("malformed id accepted: %d", w.Code)
		}
	} else if w.Code != want {
		t.Fatalf("id=%s query=%s: got status %d, want %d: %.230s", id, query, w.Code, want, w.Body.String())
	}
	return w
}

func flowData[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var payload struct {
		Code string
		Data T
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || payload.Code != "OK" {
		t.Fatalf("invalid response: %s (%v)", w.Body.String(), err)
	}
	return payload.Data
}

func TestAgentHTTPHeartbeatAndCommand(t *testing.T) {
	f := newAgentFlow(t)
	h := f.handler
	f.request(t, h.Heartbeat, "", "", "{}", 400, func(c *gin.Context) { c.Request.Header.Del("X-Agent-Token") })
	legacy := f.request(t, h.Heartbeat, "", "", `{"token":"edge-node-fixture","hostname":"desk","agentVersion":"test"}`, 200, func(c *gin.Context) { c.Request.Header.Del("X-Agent-Token") })
	if data := flowData[struct {
		NodeID uint
		Name   string
	}](t, legacy); data.NodeID != 1 || data.Name != "edge" {
		t.Fatalf("heartbeat %+v", data)
	}
	self := f.request(t, h.Self, "", "", "", 200, func(c *gin.Context) {
		c.Request.Method = http.MethodGet
		c.Request.Header.Del("X-Agent-Token")
		c.Request.Header.Set("Authorization", "Bearer "+flowToken)
	})
	if node := flowData[service.AgentSelfStatus](t, self); node.ID != 1 || node.Status != "online" || node.LastSeen.IsZero() {
		t.Fatalf("self status %+v", node)
	}
	ctx := t.Context()
	id, err := h.agentService.EnqueueCommand(ctx, 1, model.AgentCommandTypeListDir, map[string]string{"path": "docs"})
	if err != nil {
		t.Fatal(err)
	}
	command := flowData[struct{ Command *service.AgentCommandPayload }](t, f.request(t, h.Poll, "", "", "", 200)).Command
	if command == nil || command.ID != id || command.Type != model.AgentCommandTypeListDir || !bytes.Contains(command.Payload, []byte("docs")) {
		t.Fatalf("claimed %+v", command)
	}
	empty := f.request(t, h.Poll, "", "", "", 200)
	if empty.Header().Get("Cache-Control") != "no-store" || flowData[struct{ Command *service.AgentCommandPayload }](t, empty).Command != nil {
		t.Fatal("command claimed twice or poll cached")
	}
	f.request(t, h.SubmitCommandResult, fmt.Sprint(id), "", `{"success":true,"result":{"entries":[]}}`, 200)
	done, err := f.commands.FindByID(ctx, id)
	if err != nil || done == nil || done.Status != model.AgentCommandStatusSucceeded || done.Result != `{"entries":[]}` {
		t.Fatalf("command result: %+v %v", done, err)
	}
}

func TestAgentHTTPMasterRelayRoundTrip(t *testing.T) {
	f := newAgentFlow(t)
	h := f.handler
	ctx := t.Context()
	for _, q := range []string{"", "?recordId=1"} {
		w := f.request(t, h.GetTaskSpec, "1", q, "", 200)
		spec := flowData[service.AgentTaskSpec](t, w)
		if w.Header().Get("Cache-Control") != "no-store" || spec.TaskID != 1 || len(spec.StorageTargets) != 1 || spec.StorageTargets[0].TransferMode != storage.TransferModeMasterRelay || (spec.RecordStartedAt != nil) != (q != "") {
			t.Fatal("unexpected task spec or relay configuration")
		}
	}
	f.request(t, h.UpdateRecord, "1", "", `{"status":"running","logAppend":"uploading"}`, 200)
	body := "\x00sample\xff\nbytes"
	checksum := fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
	f.request(t, h.UploadArtifact, "1", "", body, 200, func(c *gin.Context) {
		c.Request.Method = http.MethodPut
		c.Request.Header.Set("Content-Type", "application/octet-stream")
		c.Request.Header.Set("X-BackupX-Object-Key", f.backupKey)
		c.Request.Header.Set("X-BackupX-SHA256", checksum)
	})
	update := service.AgentRecordUpdate{Status: "success", StorageTargetID: 1, StorageTransferMode: storage.TransferModeMasterRelay, StoragePath: f.backupKey, Checksum: checksum, FileSize: int64(len(body)), FileName: "docs.tar"}
	raw, err := json.Marshal(update)
	if err != nil {
		t.Fatal(err)
	}
	f.request(t, h.UpdateRecord, "1", "", string(raw), 200)
	record, err := f.records.FindByID(ctx, 1)
	if err != nil || record == nil || record.Status != "success" || record.StoragePath != f.backupKey || record.LogContent != "uploading" {
		t.Fatalf("backup status: %+v %v", record, err)
	}
	restore := &model.RestoreRecord{ID: 1, TaskID: 1, BackupRecordID: 1, NodeID: 1, Status: "running", StartedAt: time.Now().UTC()}
	if err := f.restores.Create(ctx, restore); err != nil {
		t.Fatal(err)
	}
	w := f.request(t, h.GetRestoreSpec, "1", "", "", 200)
	spec := flowData[service.AgentRestoreSpec](t, w)
	if w.Header().Get("Cache-Control") != "no-store" || spec.BackupRecordID != 1 || spec.Storage.TransferMode != storage.TransferModeMasterRelay || spec.Checksum != checksum || len(spec.Artifacts) != 1 || bytes.Contains(w.Body.Bytes(), []byte("basePath")) {
		t.Fatal("invalid restore spec")
	}
	for _, q := range []string{"", "?recordId=1"} {
		download := f.request(t, h.DownloadRestoreArtifact, "1", q, "", 200, func(c *gin.Context) { c.Request.Method = http.MethodGet })
		if download.Body.String() != body || download.Header().Get("Content-Length") != strconv.Itoa(len(body)) || download.Header().Get("Content-Type") != "application/octet-stream" {
			t.Fatal("relayed artifact mismatch")
		}
	}
	f.request(t, h.UpdateRestore, "1", "", `{"status":"other"}`, 400)
	f.request(t, h.UpdateRestore, "1", "", `{"status":"success","logAppend":"restored"}`, 200)
	f.request(t, h.UpdateRestore, "1", "", `{"status":"failed","errorMessage":"late report"}`, 200)
	got, err := f.restores.FindByID(ctx, 1)
	if err != nil || got == nil || got.Status != "success" || got.LogContent != "restored" || got.CompletedAt == nil {
		t.Fatalf("restore status: %+v %v", got, err)
	}
	f.request(t, h.DownloadRestoreArtifact, "1", "", "", 400)
}

func TestAgentHTTPRejectsIncompleteRequests(t *testing.T) {
	f := newAgentFlow(t)
	h := f.handler
	for _, call := range []gin.HandlerFunc{h.Poll, h.Self, h.SubmitCommandResult, h.GetTaskSpec, h.UpdateRecord, h.UploadArtifact, h.GetRestoreSpec, h.UpdateRestore, h.DownloadRestoreArtifact} {
		w := f.request(t, call, "1", "", "", 401, func(c *gin.Context) { c.Request.Header.Del("X-Agent-Token") })
		if !strings.Contains(w.Body.String(), "NODE_INVALID_TOKEN") {
			t.Fatalf("missing token: %s", w.Body)
		}
	}
	for _, call := range []gin.HandlerFunc{h.SubmitCommandResult, h.GetTaskSpec, h.UpdateRecord, h.UploadArtifact, h.GetRestoreSpec, h.UpdateRestore, h.DownloadRestoreArtifact} {
		f.request(t, call, "missing", "", "{}", invalidFlowID)
	}
	for _, call := range []gin.HandlerFunc{h.SubmitCommandResult, h.UpdateRecord, h.UpdateRestore} {
		w := f.request(t, call, "1", "", "{", 400)
		if !strings.Contains(w.Body.String(), "INVALID_INPUT") {
			t.Fatalf("invalid JSON: %s", w.Body)
		}
	}
	for _, call := range []gin.HandlerFunc{h.GetTaskSpec, h.DownloadRestoreArtifact} {
		for _, q := range []string{"?recordId=0", "?recordId=invalid"} {
			f.request(t, call, "1", q, "", 400)
		}
	}
	for _, call := range []gin.HandlerFunc{h.GetRestoreSpec, h.UpdateRestore, h.DownloadRestoreArtifact, h.SubmitCommandResult, h.UpdateRecord, h.GetTaskSpec} {
		f.request(t, call, "999", "", "{}", 404)
	}
	f.request(t, h.UploadArtifact, "1", "", "body", invalidFlowID, func(c *gin.Context) { c.Params[1].Value = "invalid" })
	f.request(t, h.UploadArtifact, "1", "", "body", 411, func(c *gin.Context) { c.Request.ContentLength = -1 })
	f.request(t, h.UploadArtifact, "1", "", "body", 400)
	disabled := NewAgentHandler(h.agentService, h.nodeService, nil)
	for _, call := range []gin.HandlerFunc{disabled.GetRestoreSpec, disabled.UpdateRestore, disabled.DownloadRestoreArtifact} {
		w := f.request(t, call, "1", "", "{}", 503)
		if !strings.Contains(w.Body.String(), "RESTORE_SERVICE_DISABLED") {
			t.Fatalf("disabled restore: %s", w.Body)
		}
	}
}
