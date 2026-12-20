package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
)

type replicationTestHarness struct {
	repl      *ReplicationService
	execution *BackupExecutionService
	records   repository.BackupRecordRepository
	destDir   string
	srcDir    string
}

func newReplicationTestHarness(t *testing.T) *replicationTestHarness {
	t.Helper()
	baseDir := t.TempDir()
	sourceData := filepath.Join(baseDir, "data")
	srcStore := filepath.Join(baseDir, "src-store")
	destStore := filepath.Join(baseDir, "dest-store")
	if err := os.MkdirAll(sourceData, 0o755); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceData, "index.html"), []byte("hello-replicate"), 0o644); err != nil {
		t.Fatalf("write data: %v", err)
	}
	db := newServiceTestDatabase(t)
	cipher := codec.NewConfigCipher("replicate-secret")
	targets := repository.NewStorageTargetRepository(db)
	tasks := repository.NewBackupTaskRepository(db)
	records := repository.NewBackupRecordRepository(db)
	replications := repository.NewReplicationRecordRepository(db)
	nodes := repository.NewNodeRepository(db)

	mkTarget := func(name, basePath string) {
		cfg, err := cipher.EncryptJSON(map[string]any{"basePath": basePath})
		if err != nil {
			t.Fatalf("EncryptJSON: %v", err)
		}
		if err := targets.Create(context.Background(), &model.StorageTarget{Name: name, Type: string(storage.ProviderTypeLocalDisk), Enabled: true, ConfigCiphertext: cfg, ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
			t.Fatalf("create target %s: %v", name, err)
		}
	}
	mkTarget("src", srcStore)   // ID 1
	mkTarget("dest", destStore) // ID 2

	task := &model.BackupTask{Name: "repl-test", Type: "file", Enabled: true, SourcePath: sourceData, StorageTargetID: 1, NodeID: 0, RetentionDays: 30, Compression: "gzip", MaxBackups: 10, LastStatus: "idle"}
	if err := tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("create task: %v", err)
	}

	logHub := backup.NewLogHub()
	runnerRegistry := backup.NewRegistry(backup.NewFileRunner(), backup.NewSQLiteRunner(), backup.NewMySQLRunner(nil), backup.NewPostgreSQLRunner(nil))
	storageRegistry := storage.NewRegistry(storageRclone.NewLocalDiskFactory())
	execution := NewBackupExecutionService(tasks, records, targets, storageRegistry, runnerRegistry, logHub, nil, cipher, nil, baseDir, 2, 10, "")
	repl := NewReplicationService(replications, records, targets, nodes, storageRegistry, cipher, baseDir, 2)

	return &replicationTestHarness{repl: repl, execution: execution, records: records, destDir: destStore, srcDir: srcStore}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// TestReplicationService_MirrorsToDestTarget 覆盖正常路径：把成功备份从源存储复制到目标存储，
// 目标出现对象、源保留（复制非移动），记录终态为 success。
func TestReplicationService_MirrorsToDestTarget(t *testing.T) {
	h := newReplicationTestHarness(t)
	bus := NewEventBroadcaster()
	events, closeEvents := bus.Subscribe(2)
	defer closeEvents()
	h.repl.SetBroadcaster(bus)
	ctx := context.Background()
	backupDetail, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}
	if backupDetail.Status != "success" {
		t.Fatalf("expected backup success, got %s", backupDetail.Status)
	}
	if countFiles(t, h.destDir) != 0 {
		t.Fatalf("dest store should be empty before replication")
	}

	clients := trackLocalProviders(h.repl.storageRegistry)
	done := make(chan struct{})
	h.repl.async = func(job func(context.Context)) bool {
		go func() { job(context.Background()); close(done) }()
		return true
	}
	summary, err := h.repl.Start(ctx, backupDetail.ID, 2, "tester")
	if err != nil {
		t.Fatalf("replication Start: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("replication did not complete in time")
	}

	clients.checkReleased(t, 2)
	final, err := h.repl.Get(ctx, summary.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if final.Status != model.ReplicationStatusSuccess {
		t.Fatalf("expected replication success, got %s (err=%s)", final.Status, final.ErrorMessage)
	}
	if final.Checksum != backupDetail.Checksum || final.FileSize != backupDetail.FileSize {
		t.Fatalf("copied digest or size does not match source: %+v", final)
	}
	if len(events) != 1 {
		t.Fatalf("expected one replication event, got %d", len(events))
	}
	if event := <-events; event.Type != "replication_success" || event.Fields["replicationId"] != final.ID || event.Fields["backupRecordId"] != backupDetail.ID || event.Fields["destTargetId"] != uint(2) {
		t.Fatalf("unexpected replication event: %+v", event)
	}
	if countFiles(t, h.destDir) == 0 {
		t.Fatal("dest store should contain the replicated object")
	}
	if countFiles(t, h.srcDir) == 0 {
		t.Fatal("source object must remain after replication (copy, not move)")
	}
}

// TestReplicationService_RejectsSameTarget 校验：目标与源相同时同步拒绝。
func TestReplicationService_RejectsSameTarget(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx := context.Background()
	backupDetail, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}
	// 备份写到 target 1；以 target 1 作为复制目标应被拒绝。
	if _, err := h.repl.Start(ctx, backupDetail.ID, 1, "tester"); err == nil {
		t.Fatal("expected error when dest target equals source")
	} else if !strings.Contains(err.Error(), "目标存储无效或与源相同") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMultiTargetBackupPrefersSuccessfulPrimary(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx := context.Background()
	task, err := h.execution.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.StorageTargets = []model.StorageTarget{{ID: 1}, {ID: 2}}
	if err := h.execution.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	backup, err := h.execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if backup.StorageTargetID != task.StorageTargetID || len(backup.StorageUploadResults) != 2 {
		t.Fatalf("expected both copies with primary %d, got %+v", task.StorageTargetID, backup)
	}
	for _, result := range backup.StorageUploadResults {
		if result.Status != "success" {
			t.Fatalf("upload failed: %+v", result)
		}
	}
	if _, err := h.repl.Start(ctx, backup.ID, 2, "tester"); err == nil || !strings.Contains(err.Error(), "原始副本") {
		t.Fatalf("expected secondary upload to be protected from overwrite, got %v", err)
	}
}

func TestReplicationRejectsIncompleteObjects(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx := context.Background()
	for _, record := range []*model.BackupRecord{
		{BackupKind: model.BackupKindRepository, StoragePath: "snapshots/1"},
		{BackupKind: model.BackupKindFull, StoragePath: " "},
	} {
		record.Status, record.TaskID, record.StorageTargetID = model.BackupRecordStatusSuccess, 1, 1
		if err := h.records.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
		if _, err := h.repl.Start(ctx, record.ID, 2, "tester"); err == nil {
			t.Fatalf("accepted incomplete %s object", record.BackupKind)
		}
	}
	if copies, err := h.repl.List(ctx, ReplicationRecordListInput{}); err != nil || len(copies) != 0 {
		t.Fatalf("unexpected replication jobs: %+v, %v", copies, err)
	}
}

func TestReplicationReservesDestinationUntilJobReturns(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx := context.Background()
	source, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	var pending func(context.Context)
	h.repl.async = func(job func(context.Context)) bool {
		pending = job
		return true
	}
	if _, err := h.repl.Start(ctx, source.ID, 2, "system"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.repl.Start(ctx, source.ID, 2, "tester"); err == nil || !strings.Contains(err.Error(), "已有复制任务") {
		t.Fatalf("duplicate job was not rejected: %v", err)
	}
	pending(ctx)
	h.repl.async = func(func(context.Context)) bool { return false }
	if _, err := h.repl.Start(ctx, source.ID, 2, "tester"); err == nil {
		t.Fatal("expected unavailable runner")
	}
	h.repl.async = func(job func(context.Context)) bool { job(ctx); return true }
	if _, err := h.repl.Start(ctx, source.ID, 2, "tester"); err != nil {
		t.Fatalf("destination still reserved after runner rejection: %v", err)
	}
	if jobs, err := h.repl.List(ctx, ReplicationRecordListInput{}); err != nil || len(jobs) != 3 {
		t.Fatalf("expected three attempts without a duplicate record: %+v, %v", jobs, err)
	}
}

func TestAutomaticReplicationReadsFinalizedSource(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx := context.Background()
	task, err := h.execution.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.ReplicationTargetIDs = "2"
	if err := h.execution.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	h.execution.SetReplicationTrigger(h.repl)
	h.repl.async = func(job func(context.Context)) bool { job(ctx); return true }

	source, err := h.execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil || source.Status != model.BackupRecordStatusSuccess {
		t.Fatalf("backup: %+v %v", source, err)
	}
	copies, err := h.repl.List(ctx, ReplicationRecordListInput{BackupRecordID: &source.ID})
	if err != nil || len(copies) != 1 {
		t.Fatalf("expected one automatic replica for successful backup #%d, got %d: %v", source.ID, len(copies), err)
	}
	replica := copies[0]
	if replica.Status != model.ReplicationStatusSuccess || replica.TriggeredBy != "system" || replica.SourceTargetID != 1 || replica.DestTargetID != 2 {
		t.Fatalf("unexpected automatic replica: %+v", replica)
	}
	for _, dir := range []string{h.srcDir, h.destDir} {
		sum, err := fileSHA256(filepath.Join(dir, filepath.FromSlash(source.StoragePath)))
		if err != nil || sum != source.Checksum {
			t.Fatalf("artifact does not match original checksum: %v", err)
		}
	}
}

func TestReplicationRejectsCorruptSourceBeforeUpload(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason string
	}{
		{"truncated", "大小不匹配"}, {"same size", "SHA-256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newReplicationTestHarness(t)
			ctx := context.Background()
			h.repl.async = func(job func(context.Context)) bool { job(ctx); return true }
			source, err := h.execution.RunTaskByIDSync(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(h.srcDir, filepath.FromSlash(source.StoragePath))
			original, err := os.ReadFile(path)
			if err != nil || len(original) == 0 {
				t.Fatalf("cannot read test artifact: %v", err)
			}
			if tc.name == "truncated" {
				original = original[:len(original)-1]
			} else {
				original[0] ^= 1
			}
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
			clients := trackLocalProviders(h.repl.storageRegistry)
			rep, err := h.repl.Start(ctx, source.ID, 2, "tester")
			if err != nil {
				t.Fatal(err)
			}
			clients.checkReleased(t, 1)
			final, err := h.repl.Get(ctx, rep.ID)
			if err != nil || final.Status != model.ReplicationStatusFailed || !strings.Contains(final.ErrorMessage, tc.reason) {
				t.Fatalf("corrupt source: %+v %v", final, err)
			}
			if _, err := os.Stat(filepath.Join(h.destDir, filepath.FromSlash(source.StoragePath))); !os.IsNotExist(err) {
				t.Fatalf("unexpected destination file: %v", err)
			}
			residual, err := filepath.Glob(filepath.Join(h.repl.tempDir, "replicate-*"))
			if err != nil || len(residual) != 0 {
				t.Fatalf("temporary file cleanup: %v %v", residual, err)
			}
		})
	}
}

func TestReplicationRechecksQueuedDestination(t *testing.T) {
	for _, change := range []string{"停用", "配置已变更"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			h := newReplicationTestHarness(t)
			source, err := h.execution.RunTaskByIDSync(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			var pending func(context.Context)
			h.repl.async = func(job func(context.Context)) bool { pending = job; return true }
			rep, err := h.repl.Start(ctx, source.ID, 2, "tester")
			if err != nil {
				t.Fatal(err)
			}
			other := t.TempDir()
			target, err := h.repl.targets.FindByID(ctx, 2)
			if err != nil {
				t.Fatal(err)
			}
			if change == "停用" {
				target.Enabled = false
			} else {
				target.ConfigCiphertext, err = h.repl.cipher.EncryptJSON(map[string]any{"basePath": other})
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := h.repl.targets.Update(ctx, target); err != nil {
				t.Fatal(err)
			}
			pending(ctx)
			final, err := h.repl.Get(ctx, rep.ID)
			if err != nil || final.Status != model.ReplicationStatusFailed || !strings.Contains(final.ErrorMessage, change) {
				t.Fatalf("unexpected result: %+v %v", final, err)
			}
			for _, dir := range []string{other, h.destDir} {
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(source.StoragePath))); !os.IsNotExist(err) {
					t.Fatalf("unexpected write to %s: %v", dir, err)
				}
			}
		})
	}
}

func TestReplicationQuotaAllowsReplacementButRejectsNewCopies(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx := t.Context()
	h.repl.async = func(job func(context.Context)) bool { job(ctx); return true }
	run := func(id uint, status string) {
		t.Helper()
		start, err := h.repl.Start(ctx, id, 2, "tester")
		if err != nil {
			t.Fatal(err)
		}
		final, err := h.repl.Get(ctx, start.ID)
		if err != nil || final.Status != status || (status == "failed" && !strings.Contains(final.ErrorMessage, "配额")) {
			t.Fatalf("replication: %+v %v", final, err)
		}
	}
	first, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || first.FileSize < 1 {
		t.Fatalf("backup: %+v %v", first, err)
	}
	setStorageQuota(t, h.repl.targets, 2, first.FileSize)
	run(first.ID, "success")
	run(first.ID, "success")
	second, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	run(second.ID, "failed")
	if sum, err := fileSHA256(filepath.Join(h.destDir, filepath.FromSlash(first.StoragePath))); err != nil || sum != first.Checksum {
		t.Fatalf("lost original: %v", err)
	}
	if _, err := os.Stat(filepath.Join(h.destDir, filepath.FromSlash(second.StoragePath))); !os.IsNotExist(err) {
		t.Fatalf("unexpected new replica: %v", err)
	}
}

func TestAutomaticReplicationQuotaUsesActualSizeWhenMissing(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx := t.Context()
	h.repl.async = func(job func(context.Context)) bool { job(ctx); return true }
	detail, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	record, err := h.records.FindByID(ctx, detail.ID)
	if err != nil {
		t.Fatal(err)
	}
	record.FileSize = 0
	if err := h.records.Update(ctx, record); err != nil {
		t.Fatal(err)
	}
	setStorageQuota(t, h.repl.targets, 2, 1)
	task, err := h.execution.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.ReplicationTargetIDs = "2"
	h.repl.TriggerAutoReplication(ctx, task, record)
	copies, err := h.repl.List(ctx, ReplicationRecordListInput{BackupRecordID: &record.ID})
	if err != nil || len(copies) != 1 || copies[0].Status != "failed" || !strings.Contains(copies[0].ErrorMessage, "配额") || countFiles(t, h.destDir) != 0 {
		t.Fatalf("auto copy: %+v %v", copies, err)
	}
}

func TestReplicationNeverOverwritesAnotherRecord(t *testing.T) {
	ctx := t.Context()
	h := newReplicationTestHarness(t)
	source, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || source.Status != "success" {
		t.Fatalf("source: %+v %v", source, err)
	}
	var pending func(context.Context)
	h.repl.async = func(job func(context.Context)) bool { pending = job; return true }
	job, err := h.repl.Start(ctx, source.ID, 2, "tester")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(h.destDir, filepath.FromSlash(source.StoragePath))
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("independent"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := &model.BackupRecord{TaskID: 1, StorageTargetID: 2, StoragePath: source.StoragePath, Locked: true, Status: "success"}
	if err := h.records.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	pending(ctx)
	final, err := h.repl.Get(ctx, job.ID)
	if err != nil || final.Status != "failed" || !strings.Contains(final.ErrorMessage, "目标路径已有") {
		t.Fatalf("queued copy: %+v %v", final, err)
	}
	if _, err := h.repl.Start(ctx, source.ID, 2, "tester"); err == nil || !strings.Contains(err.Error(), "目标路径已有") {
		t.Fatalf("retry: %v", err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "independent" {
		t.Fatalf("target replaced: %v", err)
	}
}
