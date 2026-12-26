package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
	"github.com/glebarez/sqlite"
)

// fakeDispatcher 捕获入队调用，用于验证远程路由。
type fakeDispatcher struct {
	mu    sync.Mutex
	calls []dispatcherCall
}

type dispatcherCall struct {
	NodeID  uint
	CmdType string
	Payload map[string]any
}

func (f *fakeDispatcher) EnqueueCommand(_ context.Context, nodeID uint, cmdType string, payload any) (uint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := json.Marshal(payload)
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	f.calls = append(f.calls, dispatcherCall{NodeID: nodeID, CmdType: cmdType, Payload: m})
	return uint(len(f.calls)), nil
}

func (f *fakeDispatcher) snapshot() []dispatcherCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]dispatcherCall, len(f.calls))
	copy(out, f.calls)
	return out
}

type restoreTestHarness struct {
	service    *RestoreService
	execution  *BackupExecutionService
	records    repository.BackupRecordRepository
	restores   repository.RestoreRecordRepository
	tasks      repository.BackupTaskRepository
	nodes      repository.NodeRepository
	dispatcher *fakeDispatcher
	sourceDir  string
	storageDir string
}

func newRestoreTestHarness(t *testing.T, remoteNode bool) *restoreTestHarness {
	t.Helper()
	baseDir := t.TempDir()
	sourceDir := filepath.Join(baseDir, "source")
	storageDir := filepath.Join(baseDir, "storage")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("mkdir source: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte("hello-restore"), 0o644); err != nil {
		t.Fatalf("write source file: %v", err)
	}
	db := newServiceTestDatabase(t)
	cipher := codec.NewConfigCipher("restore-secret")
	targets := repository.NewStorageTargetRepository(db)
	tasks := repository.NewBackupTaskRepository(db)
	records := repository.NewBackupRecordRepository(db)
	restores := repository.NewRestoreRecordRepository(db)
	nodes := repository.NewNodeRepository(db)
	targetCipher, err := cipher.EncryptJSON(map[string]any{"basePath": storageDir})
	if err != nil {
		t.Fatalf("EncryptJSON: %v", err)
	}
	if err := targets.Create(context.Background(), &model.StorageTarget{Name: "local", Type: string(storage.ProviderTypeLocalDisk), Enabled: true, ConfigCiphertext: targetCipher, ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("create target: %v", err)
	}

	// 构造本机节点（始终存在）+ 可选远程节点
	localNode := &model.Node{Name: "local", Token: "local-token", Status: model.NodeStatusOnline, IsLocal: true, LastSeen: time.Now().UTC()}
	if err := db.Create(localNode).Error; err != nil {
		t.Fatalf("seed local node: %v", err)
	}
	taskNodeID := uint(0)
	if remoteNode {
		remote := &model.Node{Name: "edge-1", Token: "remote-token", Status: model.NodeStatusOnline, IsLocal: false, LastSeen: time.Now().UTC()}
		if err := db.Create(remote).Error; err != nil {
			t.Fatalf("seed remote node: %v", err)
		}
		taskNodeID = remote.ID
	}

	task := &model.BackupTask{Name: "restore-test", Type: "file", Enabled: true, SourcePath: sourceDir, StorageTargetID: 1, NodeID: taskNodeID, RetentionDays: 30, Compression: "gzip", MaxBackups: 10, LastStatus: "idle"}
	if err := tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("create task: %v", err)
	}

	logHub := backup.NewLogHub()
	runnerRegistry := backup.NewRegistry(backup.NewFileRunner(), backup.NewMySQLRunner(nil), backup.NewSQLiteRunner(), backup.NewPostgreSQLRunner(nil))
	storageRegistry := storage.NewRegistry(storageRclone.NewLocalDiskFactory())

	execution := NewBackupExecutionService(tasks, records, targets, storageRegistry, runnerRegistry, logHub, nil, cipher, nil, baseDir, 2, 10, "")
	dispatcher := &fakeDispatcher{}
	restoreLogHub := backup.NewLogHub()
	restoreService := NewRestoreService(restores, records, repository.NewReplicationRecordRepository(db), tasks, targets, nodes, storageRegistry, runnerRegistry, restoreLogHub, cipher, dispatcher, baseDir, 2)

	return &restoreTestHarness{
		service:    restoreService,
		execution:  execution,
		records:    records,
		restores:   restores,
		tasks:      tasks,
		nodes:      nodes,
		dispatcher: dispatcher,
		sourceDir:  sourceDir,
		storageDir: storageDir,
	}
}

func TestRestoreServiceStart_LocalNodeExecutesInline(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()

	// 先跑一次备份产出源备份记录
	backupDetail, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}
	if backupDetail.Status != "success" {
		t.Fatalf("expected backup success, got %s", backupDetail.Status)
	}

	// 清空源目录，期望 restore 把它还原
	if err := os.RemoveAll(h.sourceDir); err != nil {
		t.Fatalf("remove source: %v", err)
	}

	// 用同步 async 让测试可等待
	clients := trackLocalProviders(h.service.storageRegistry)
	done := make(chan struct{})
	h.service.async = func(job func(context.Context)) bool {
		go func() {
			job(context.Background())
			close(done)
		}()
		return true
	}
	detail, err := h.service.Start(ctx, backupDetail.ID, "tester")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if detail.Status != model.RestoreRecordStatusRunning {
		t.Fatalf("expected initial status running, got %s", detail.Status)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("restore did not complete in time")
	}
	clients.checkReleased(t, 1)

	final, err := h.service.Get(ctx, detail.ID)
	if err != nil {
		t.Fatalf("Get final: %v", err)
	}
	if final.Status != model.RestoreRecordStatusSuccess {
		t.Fatalf("expected success, got %s (err=%s)", final.Status, final.ErrorMessage)
	}
	if final.TriggeredBy != "tester" {
		t.Fatalf("expected triggeredBy=tester, got %q", final.TriggeredBy)
	}
	content, err := os.ReadFile(filepath.Join(h.sourceDir, "index.html"))
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if string(content) != "hello-restore" {
		t.Fatalf("unexpected restored content: %s", string(content))
	}
	if len(h.dispatcher.snapshot()) != 0 {
		t.Fatalf("expected no dispatcher calls for local node, got %d", len(h.dispatcher.snapshot()))
	}
}

func TestRestoreServiceStart_RepositoryRecord(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task: %v", err)
	}
	task.BackupMode = model.BackupModeRepository
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatalf("Update repository task: %v", err)
	}

	backupDetail, err := h.execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatalf("RunTaskByIDSync repository: %v", err)
	}
	if backupDetail.BackupKind != model.BackupKindRepository {
		t.Fatalf("expected repository backup, got %#v", backupDetail)
	}
	if err := os.RemoveAll(h.sourceDir); err != nil {
		t.Fatalf("remove source: %v", err)
	}

	done := make(chan struct{})
	h.service.async = func(job func(context.Context)) bool {
		go func() {
			job(context.Background())
			close(done)
		}()
		return true
	}
	detail, err := h.service.Start(ctx, backupDetail.ID, "repository-test")
	if err != nil {
		t.Fatalf("Start repository restore: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("repository restore did not complete in time")
	}
	final, err := h.service.Get(ctx, detail.ID)
	if err != nil {
		t.Fatalf("Get repository restore: %v", err)
	}
	if final.Status != model.RestoreRecordStatusSuccess {
		t.Fatalf("expected repository restore success, got %s (err=%s)", final.Status, final.ErrorMessage)
	}
	content, err := os.ReadFile(filepath.Join(h.sourceDir, "index.html"))
	if err != nil {
		t.Fatalf("read repository-restored file: %v", err)
	}
	if string(content) != "hello-restore" {
		t.Fatalf("unexpected repository-restored content: %q", content)
	}
}

// TestRestoreServiceStart_RejectsCorruptedBackup 验证恢复在还原前做 SHA-256 完整性
// 校验：若已存储的备份对象被损坏/篡改，恢复必须失败且不触碰源数据。
func TestRestoreServiceStart_RejectsCorruptedBackup(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()

	backupDetail, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}
	if backupDetail.Status != "success" {
		t.Fatalf("expected backup success, got %s", backupDetail.Status)
	}

	// 破坏已存储的备份对象：追加垃圾字节，使其 SHA-256 与记录不符。
	corrupted := false
	if walkErr := filepath.Walk(h.storageDir, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() {
			return walkErr
		}
		f, openErr := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
		if openErr != nil {
			return openErr
		}
		defer f.Close()
		if _, writeErr := f.WriteString("corrupt"); writeErr != nil {
			return writeErr
		}
		corrupted = true
		return nil
	}); walkErr != nil {
		t.Fatalf("corrupt walk: %v", walkErr)
	}
	if !corrupted {
		t.Fatal("did not find a stored backup object to corrupt")
	}

	if err := os.RemoveAll(h.sourceDir); err != nil {
		t.Fatalf("remove source: %v", err)
	}

	done := make(chan struct{})
	h.service.async = func(job func(context.Context)) bool {
		go func() { job(context.Background()); close(done) }()
		return true
	}
	detail, err := h.service.Start(ctx, backupDetail.ID, "tester")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("restore did not complete in time")
	}

	final, err := h.service.Get(ctx, detail.ID)
	if err != nil {
		t.Fatalf("Get final: %v", err)
	}
	if final.Status != model.RestoreRecordStatusFailed {
		t.Fatalf("expected restore to FAIL on corrupted backup, got %s (err=%s)", final.Status, final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage, "完整性校验失败") && !strings.Contains(final.ErrorMessage, "SHA-256") {
		t.Fatalf("expected checksum failure message, got %q", final.ErrorMessage)
	}
	// 校验阶段即中止，不应触碰源数据。
	if _, statErr := os.Stat(filepath.Join(h.sourceDir, "index.html")); statErr == nil {
		t.Fatal("source must not be restored when checksum verification fails")
	}
}

// TestRestoreServiceStart_RestoresToAlternatePath 验证恢复到指定目录：归档落在指定目录，
// 且相对路径被拒绝。
func TestRestoreServiceStart_RestoresToAlternatePath(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()

	backupDetail, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}
	if backupDetail.Status != "success" {
		t.Fatalf("expected backup success, got %s", backupDetail.Status)
	}

	altDir := filepath.Join(t.TempDir(), "restore-here")

	// 相对路径应被拒绝（且不创建恢复记录）。
	if _, relErr := h.service.StartSelective(ctx, backupDetail.ID, nil, "relative/path", "tester"); relErr == nil {
		t.Fatal("relative target path should be rejected")
	}

	done := make(chan struct{})
	h.service.async = func(job func(context.Context)) bool {
		go func() {
			job(context.Background())
			close(done)
		}()
		return true
	}
	detail, err := h.service.StartSelective(ctx, backupDetail.ID, nil, altDir, "tester")
	if err != nil {
		t.Fatalf("StartSelective(altDir): %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("restore did not complete in time")
	}

	final, err := h.service.Get(ctx, detail.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if final.Status != model.RestoreRecordStatusSuccess {
		t.Fatalf("expected success, got %s (err=%s)", final.Status, final.ErrorMessage)
	}
	if detail.TargetPath != altDir || final.TargetPath != altDir {
		t.Fatalf("restore target missing from initial or completed detail: %q / %q", detail.TargetPath, final.TargetPath)
	}
	// 源目录 basename 为 "source"，归档解压到 altDir/source/index.html。
	got, err := os.ReadFile(filepath.Join(altDir, "source", "index.html"))
	if err != nil {
		t.Fatalf("read restored file at alternate path: %v", err)
	}
	if string(got) != "hello-restore" {
		t.Fatalf("unexpected restored content at alt path: %q", string(got))
	}
}

func TestMissingClusterNodeNeverFallsBackToMaster(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := context.Background()
	original, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	missing := &nodeRepoStub{}
	h.execution.SetClusterDependencies(missing, h.dispatcher)
	h.service.nodeRepo = missing
	if _, err := h.execution.RunTaskByIDSync(ctx, 1); err == nil || !strings.Contains(err.Error(), "已停止调度") {
		t.Fatalf("missing node did not stop backup: %v", err)
	}
	if _, err := h.service.Start(ctx, original.ID, "test"); err == nil || !strings.Contains(err.Error(), "已停止调度") {
		t.Fatalf("missing node did not stop restore: %v", err)
	}
	if calls := h.dispatcher.snapshot(); len(calls) != 0 {
		t.Fatalf("unexpected commands: %+v", calls)
	}
}

func TestRestoreServiceStart_RemoteNodeEnqueuesCommand(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := context.Background()

	// 备份服务按单机模式生成测试记录，恢复服务按集群模式路由。
	backupDetail, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}

	detail, err := h.service.Start(ctx, backupDetail.ID, "tester-remote")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if detail.Status != model.RestoreRecordStatusRunning {
		t.Fatalf("expected running, got %s", detail.Status)
	}
	calls := h.dispatcher.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected exactly 1 dispatcher call, got %d", len(calls))
	}
	if calls[0].CmdType != model.AgentCommandTypeRestoreRecord {
		t.Fatalf("expected cmdType %s, got %s", model.AgentCommandTypeRestoreRecord, calls[0].CmdType)
	}
	if rid, ok := calls[0].Payload["restoreRecordId"].(float64); !ok || uint(rid) != detail.ID {
		t.Fatalf("expected restoreRecordId=%d in payload, got %#v", detail.ID, calls[0].Payload)
	}
}

func TestRestoreServiceStart_KeepsMasterBackupLocalAfterTaskMoves(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := context.Background()
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	remote := task.NodeID
	task.NodeID = 0
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	source, err := h.execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	task.NodeID = remote
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	h.service.async = func(job func(context.Context)) bool {
		job(ctx)
		return true
	}
	dest := t.TempDir()
	detail, err := h.service.StartSelective(ctx, source.ID, nil, dest, "operator")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Status != model.RestoreRecordStatusSuccess || detail.NodeID != 0 || len(h.dispatcher.snapshot()) != 0 {
		t.Fatalf("restore did not stay on Master: %+v", detail)
	}
	got, err := os.ReadFile(filepath.Join(dest, "source", "index.html"))
	if err != nil || string(got) != "hello-restore" {
		t.Fatalf("unexpected restored file %q: %v", got, err)
	}
}

func TestRestoreServiceStart_UsesBackupRecordNodeForPooledTask(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := context.Background()

	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task: %v", err)
	}
	remoteNodeID := task.NodeID
	task.NodeID = 0
	task.NodePoolTag = "db"
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatalf("Update task: %v", err)
	}
	storedTask, err := h.tasks.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("FindByID stored task: %v", err)
	}
	if storedTask.NodeID != 0 {
		t.Fatalf("expected stored task NodeID to be reset to 0, got %d", storedTask.NodeID)
	}

	startedAt := time.Now().UTC()
	completedAt := startedAt.Add(time.Second)
	backupRecord := &model.BackupRecord{
		TaskID:          task.ID,
		StorageTargetID: task.StorageTargetID,
		NodeID:          remoteNodeID,
		Status:          model.BackupRecordStatusSuccess,
		FileName:        "pooled.tar.gz",
		StoragePath:     "file/2026/05/09/pooled.tar.gz",
		StartedAt:       startedAt,
		CompletedAt:     &completedAt,
	}
	if err := h.records.Create(ctx, backupRecord); err != nil {
		t.Fatalf("Create backup record: %v", err)
	}

	detail, err := h.service.Start(ctx, backupRecord.ID, "tester-pool")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if detail.NodeID != remoteNodeID {
		t.Fatalf("expected restore node %d, got %d", remoteNodeID, detail.NodeID)
	}
	calls := h.dispatcher.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected exactly 1 dispatcher call, got %d", len(calls))
	}
	if calls[0].NodeID != remoteNodeID {
		t.Fatalf("expected dispatch to node %d, got %d", remoteNodeID, calls[0].NodeID)
	}
}

func TestRestoreServiceAgentRestoreAccessUsesRestoreRecordNode(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := context.Background()

	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task: %v", err)
	}
	owner, err := h.nodes.FindByID(ctx, task.NodeID)
	if err != nil {
		t.Fatalf("FindByID owner node: %v", err)
	}
	other := &model.Node{Name: "edge-2", Token: "other-token", Status: model.NodeStatusOnline, IsLocal: false, LastSeen: time.Now().UTC()}
	if err := h.nodes.Create(ctx, other); err != nil {
		t.Fatalf("Create other node: %v", err)
	}
	startedAt := time.Now().UTC()
	completedAt := startedAt.Add(time.Second)
	artifact := []byte("central backup artifact")
	storagePath := "file/2026/05/09/remote.tar.gz"
	artifactPath := filepath.Join(h.storageDir, filepath.FromSlash(storagePath))
	if err := os.MkdirAll(filepath.Dir(artifactPath), 0o755); err != nil {
		t.Fatalf("MkdirAll artifact parent: %v", err)
	}
	if err := os.WriteFile(artifactPath, artifact, 0o600); err != nil {
		t.Fatalf("WriteFile artifact: %v", err)
	}
	backupRecord := &model.BackupRecord{
		TaskID:              task.ID,
		StorageTargetID:     task.StorageTargetID,
		NodeID:              owner.ID,
		Status:              model.BackupRecordStatusSuccess,
		FileName:            "remote.tar.gz",
		StoragePath:         storagePath,
		FileSize:            int64(len(artifact)),
		StorageTransferMode: storage.TransferModeMasterRelay,
		Checksum:            "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		StartedAt:           startedAt,
		CompletedAt:         &completedAt,
	}
	if err := h.records.Create(ctx, backupRecord); err != nil {
		t.Fatalf("Create backup record: %v", err)
	}
	restore := &model.RestoreRecord{
		BackupRecordID: backupRecord.ID,
		TaskID:         task.ID,
		NodeID:         owner.ID,
		Status:         model.RestoreRecordStatusRunning,
		StartedAt:      startedAt,
		TriggeredBy:    "agent-test",
	}
	if err := h.restores.Create(ctx, restore); err != nil {
		t.Fatalf("Create restore record: %v", err)
	}

	spec, err := h.service.GetAgentRestoreSpec(ctx, owner, restore.ID)
	if err != nil {
		t.Fatalf("owner GetAgentRestoreSpec returned error: %v", err)
	}
	if spec.RestoreRecordID != restore.ID || spec.StoragePath != backupRecord.StoragePath {
		t.Fatalf("unexpected restore spec: %#v", spec)
	}
	// Agent 端完整性校验依赖 spec 透传源备份 checksum。
	if spec.Checksum != backupRecord.Checksum {
		t.Fatalf("expected spec.Checksum=%q, got %q", backupRecord.Checksum, spec.Checksum)
	}
	if spec.Storage.TransferMode != storage.TransferModeMasterRelay {
		t.Fatalf("expected Master relay restore, got %#v", spec.Storage)
	}
	download, err := h.service.DownloadAgentArtifact(ctx, owner, restore.ID)
	if err != nil {
		t.Fatalf("DownloadAgentArtifact returned error: %v", err)
	}
	downloaded, readErr := io.ReadAll(download.Reader)
	closeErr := download.Reader.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read relayed restore artifact: read=%v close=%v", readErr, closeErr)
	}
	if !bytes.Equal(downloaded, artifact) {
		t.Fatalf("relayed restore artifact differs: %q", downloaded)
	}
	if _, err := h.service.GetAgentRestoreSpec(ctx, other, restore.ID); err == nil {
		t.Fatal("expected non-owner node to be forbidden from restore spec")
	}
	if err := h.service.UpdateAgentRestore(ctx, owner, restore.ID, AgentRestoreUpdate{
		Status:    model.RestoreRecordStatusSuccess,
		LogAppend: "done\n",
	}); err != nil {
		t.Fatalf("owner UpdateAgentRestore returned error: %v", err)
	}
	updated, err := h.restores.FindByID(ctx, restore.ID)
	if err != nil {
		t.Fatalf("FindByID restore returned error: %v", err)
	}
	if updated.Status != model.RestoreRecordStatusSuccess || updated.NodeID != owner.ID {
		t.Fatalf("unexpected updated restore record: %#v", updated)
	}
	if err := h.service.UpdateAgentRestore(ctx, other, restore.ID, AgentRestoreUpdate{LogAppend: "bad\n"}); err == nil {
		t.Fatal("expected non-owner node to be forbidden from restore update")
	}
}

func TestRestoreServiceUpdateAgentRestoreDoesNotOverwriteTerminalRecord(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := context.Background()

	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task: %v", err)
	}
	owner, err := h.nodes.FindByID(ctx, task.NodeID)
	if err != nil {
		t.Fatalf("FindByID owner node: %v", err)
	}
	startedAt := time.Now().UTC().Add(-time.Hour)
	completedAt := time.Now().UTC().Add(-time.Minute)
	restore := &model.RestoreRecord{
		BackupRecordID: 1,
		TaskID:         task.ID,
		NodeID:         owner.ID,
		Status:         model.RestoreRecordStatusFailed,
		ErrorMessage:   "timeout",
		StartedAt:      startedAt,
		CompletedAt:    &completedAt,
		TriggeredBy:    "agent-test",
	}
	if err := h.restores.Create(ctx, restore); err != nil {
		t.Fatalf("Create restore record: %v", err)
	}

	if err := h.service.UpdateAgentRestore(ctx, owner, restore.ID, AgentRestoreUpdate{
		Status:       model.RestoreRecordStatusSuccess,
		ErrorMessage: "late success",
		LogAppend:    "late log\n",
	}); err != nil {
		t.Fatalf("UpdateAgentRestore returned error: %v", err)
	}

	updated, err := h.restores.FindByID(ctx, restore.ID)
	if err != nil {
		t.Fatalf("FindByID restore returned error: %v", err)
	}
	if updated.Status != model.RestoreRecordStatusFailed {
		t.Fatalf("expected terminal restore status to remain failed, got %#v", updated)
	}
	if updated.ErrorMessage != "timeout" {
		t.Fatalf("expected terminal restore error to remain unchanged, got %q", updated.ErrorMessage)
	}
}

func TestRestoreServiceStart_FailsOnNonSuccessBackup(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()

	// 手动构造一条 failed 状态的备份记录
	startedAt := time.Now().UTC()
	failed := &model.BackupRecord{
		TaskID:          1,
		StorageTargetID: 1,
		Status:          model.BackupRecordStatusFailed,
		FileName:        "never.tar.gz",
		StoragePath:     "tasks/1/never.tar.gz",
		StartedAt:       startedAt,
	}
	if err := h.records.Create(ctx, failed); err != nil {
		t.Fatalf("create failed record: %v", err)
	}

	if _, err := h.service.Start(ctx, failed.ID, "tester"); err == nil {
		t.Fatalf("expected error when restoring from failed backup, got nil")
	}
}

func TestRestoreSelectionUsesSnapshotAndAlternateDirectory(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(h.sourceDir, "other"), []byte("skip"), 0600); err != nil {
		t.Fatal(err)
	}
	source, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
	for _, name := range []string{"", ".", "/absolute", "../relative", "source/./index.html", "source/missing", "source/not-present/child"} {
		if _, err := h.service.StartSelective(ctx, source.ID, []string{"source/index.html", name}, dest, "test"); err == nil {
			t.Fatalf("accepted invalid selection: %q", name)
		}
	}
	if records, err := h.service.List(ctx, RestoreRecordListInput{}); err != nil || len(records) != 0 {
		t.Fatalf("invalid selection created records: %+v %v", records, err)
	}
	detail, err := h.service.StartSelective(ctx, source.ID, []string{"source/index.html", "source/index.html"}, dest, "test")
	if err != nil || detail.Status != "success" || detail.SelectedPathCount != 1 {
		t.Fatalf("restore: %+v %v", detail, err)
	}
	files, err := os.ReadDir(filepath.Join(dest, "source"))
	if err != nil || len(files) != 1 || files[0].Name() != "index.html" {
		t.Fatalf("restored %v: %v", files, err)
	}
}

func TestRestoreMergesFileChainBeforePlacingLinks(t *testing.T) {
	ctx := t.Context()
	h := newRestoreTestHarness(t, false)
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.BackupMode = model.BackupModeDifferential
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(h.sourceDir, "current")
	if err := os.Symlink("index.html", name); err != nil {
		t.Fatal(err)
	}
	if full, err := h.execution.RunTaskByIDSync(ctx, 1); err != nil || full.Status != "success" {
		t.Fatalf("full: %+v %v", full, err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("published"), 0o600); err != nil {
		t.Fatal(err)
	}
	diff, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || diff.BackupKind != model.BackupKindDifferential || diff.Status != "success" {
		t.Fatalf("diff: %+v %v", diff, err)
	}
	h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
	dest := t.TempDir()
	detail, err := h.service.StartSelective(ctx, diff.ID, []string{"source/current"}, dest, "test")
	if err != nil || detail.Status != "success" {
		t.Fatalf("merge: %+v %v", detail, err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "source", "current")); err != nil || string(data) != "published" {
		t.Fatalf("restored %q: %v", data, err)
	}
}

func TestRestoreDoesNotApplyBaselineWhenDifferentialIsCorrupt(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.BackupMode = model.BackupModeDifferential
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if full, err := h.execution.RunTaskByIDSync(ctx, 1); err != nil || full.Status != "success" {
		t.Fatalf("full: %+v %v", full, err)
	}
	name := filepath.Join(h.sourceDir, "index.html")
	if err := os.WriteFile(name, []byte("next"), 0600); err != nil {
		t.Fatal(err)
	}
	diff, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || diff.BackupKind != model.BackupKindDifferential || diff.Status != "success" {
		t.Fatalf("diff: %+v %v", diff, err)
	}
	if err := os.WriteFile(filepath.Join(h.storageDir, filepath.FromSlash(diff.StoragePath)), []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
	detail, err := h.service.Start(ctx, diff.ID, "test")
	if err != nil || detail.Status != "failed" || !strings.Contains(detail.ErrorMessage, "完整性校验失败") {
		t.Fatalf("restore: %+v %v", detail, err)
	}
	got, err := os.ReadFile(name)
	if err != nil || string(got) != "active" {
		t.Fatalf("baseline overwrote current data: %q %v", got, err)
	}
}

type staleRestoreRead struct {
	repository.RestoreRecordRepository
	original model.RestoreRecord
}

func (r *staleRestoreRead) FindByID(context.Context, uint) (*model.RestoreRecord, error) {
	copy := r.original
	return &copy, nil
}

func TestRestoreFirstTerminalUpdateWins(t *testing.T) {
	for _, winner := range []string{"failed", "success"} {
		t.Run(winner, func(t *testing.T) {
			ctx := context.Background()
			h := newRestoreTestHarness(t, true)
			task, err := h.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			owner, err := h.nodes.FindByID(ctx, task.NodeID)
			if err != nil {
				t.Fatal(err)
			}
			item := createAgentServiceRestoreRecord(t, h.restores, owner.ID)
			stale := &staleRestoreRead{RestoreRecordRepository: h.restores, original: *item}
			h.service.restores = stale
			agent := &AgentService{restoreRepo: stale, afterRestore: h.service.FinishAgentRestore}
			timeout := func() error {
				return agent.failLinkedRecord(ctx, &model.AgentCommand{Type: model.AgentCommandTypeRestoreRecord, Payload: `{"restoreRecordId":1}`})
			}
			update := func(status, log string) error {
				return h.service.UpdateAgentRestore(ctx, owner, item.ID, AgentRestoreUpdate{Status: status, LogAppend: log})
			}
			logs, cancel, err := h.service.SubscribeLogs(ctx, item.ID, 10)
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			if err := update("unexpected", "invalid"); err == nil {
				t.Fatal("accepted invalid status")
			}
			if err := update("running", "first\n"); err != nil {
				t.Fatal(err)
			}
			report := func() error { return update("success", "done") }
			first, second := timeout, report
			if winner == "success" {
				first, second = report, timeout
			}
			if err := first(); err != nil {
				t.Fatal(err)
			}
			if err := second(); err != nil {
				t.Fatal(err)
			}
			if err := update("running", "late"); err != nil {
				t.Fatal(err)
			}
			got, err := h.restores.FindByID(ctx, item.ID)
			if err != nil || got.Status != winner || got.CompletedAt == nil || !strings.Contains(got.LogContent, "first") || strings.Contains(got.LogContent, "late") || strings.Contains(got.LogContent, "done") != (winner == "success") {
				t.Fatalf("wrong result: %+v %v", got, err)
			}
			var last backup.LogEvent
			for {
				select {
				case event, ok := <-logs:
					if !ok {
						if !last.Completed || last.Status != winner || len(h.service.logHub.Snapshot(item.ID)) > 0 {
							t.Fatalf("unexpected terminal event: %+v", last)
						}
						return
					}
					last = event
				default:
					t.Fatal("stream did not close")
				}
			}
		})
	}
}

func TestRestoreSQLiteToNewFileOnly(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := t.Context()
	h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.Type = model.BackupTaskTypeSQLite
	task.DBPath = filepath.Join(h.sourceDir, "ledger.db")
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open(sqlite.DriverName, task.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.ExecContext(ctx, "CREATE TABLE items(v TEXT); INSERT INTO items VALUES('before')"); err != nil {
		t.Fatal(err)
	}
	record, err := h.execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil || record.Status != "success" {
		t.Fatalf("source: %+v %v", record, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE items SET v='after'"); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "new", "副本.db")
	for _, path := range []string{"relative.db", task.DBPath, task.DBPath + "-wal", h.sourceDir, dst + "/", dst + "/../copy.db"} {
		if _, err := h.service.StartSelective(ctx, record.ID, nil, path, "tester"); err == nil {
			t.Fatalf("accepted %q", path)
		}
	}
	got, err := h.service.StartSelective(ctx, record.ID, nil, dst, "tester")
	if err != nil || got.Status != "success" || got.TargetPath != dst {
		t.Fatalf("restore: %+v %v", got, err)
	}
	if _, err := h.service.StartSelective(ctx, record.ID, nil, dst, "tester"); err == nil {
		t.Fatal("alternate file overwritten")
	}
	copyDB, err := sql.Open(sqlite.DriverName, dst)
	if err != nil {
		t.Fatal(err)
	}
	var current, restored string
	queryErr := copyDB.QueryRowContext(ctx, "SELECT v FROM items").Scan(&restored)
	if err := errors.Join(queryErr, copyDB.Close()); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT v FROM items").Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != "after" || restored != "before" {
		t.Fatalf("source=%q copy=%q", current, restored)
	}
}

func TestQueuedLocalRestoreRejectsTaskEditBeforeReadingStorage(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := t.Context()
	source, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || source.Status != "success" {
		t.Fatalf("backup: %+v, %v", source, err)
	}
	var pending func(context.Context)
	h.service.async = func(job func(context.Context)) bool { pending = job; return true }
	queued, err := h.service.Start(ctx, source.ID, "tester")
	if err != nil || pending == nil {
		t.Fatalf("queue: %v", err)
	}
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("find task: %v", err)
	}
	task.SourcePath = filepath.Join(t.TempDir(), "changed")
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(h.sourceDir, "index.html")
	if err := os.WriteFile(original, []byte("active"), 0600); err != nil {
		t.Fatal(err)
	}
	clients := trackLocalProviders(h.service.storageRegistry)
	pending(ctx)
	result, err := h.service.Get(ctx, queued.ID)
	if err != nil || result.Status != model.RestoreRecordStatusFailed || !strings.Contains(result.ErrorMessage, "任务配置已变更") {
		t.Fatalf("unexpected restore: %+v, %v", result, err)
	}
	clients.checkReleased(t, 0)
	if data, err := os.ReadFile(original); err != nil || string(data) != "active" {
		t.Fatalf("original file was touched: %q, %v", data, err)
	}
	if _, err := os.Stat(task.SourcePath); !os.IsNotExist(err) {
		t.Fatalf("unexpected new path: %v", err)
	}
}
