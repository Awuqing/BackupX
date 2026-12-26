package service

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/lifecycle"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
	"github.com/glebarez/sqlite"
)

type verifyTestHarness struct {
	verify     *VerificationService
	execution  *BackupExecutionService
	records    repository.BackupRecordRepository
	storageDir string
}

func newVerifyTestHarness(t *testing.T) *verifyTestHarness {
	t.Helper()
	baseDir := t.TempDir()
	sourceDir := filepath.Join(baseDir, "source")
	storageDir := filepath.Join(baseDir, "storage")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("mkdir source: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte("hello-verify"), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	db := newServiceTestDatabase(t)
	cipher := codec.NewConfigCipher("verify-secret")
	targets := repository.NewStorageTargetRepository(db)
	tasks := repository.NewBackupTaskRepository(db)
	records := repository.NewBackupRecordRepository(db)
	verifications := repository.NewVerificationRecordRepository(db)
	nodes := repository.NewNodeRepository(db)
	targetCipher, err := cipher.EncryptJSON(map[string]any{"basePath": storageDir})
	if err != nil {
		t.Fatalf("EncryptJSON: %v", err)
	}
	if err := targets.Create(context.Background(), &model.StorageTarget{Name: "local", Type: string(storage.ProviderTypeLocalDisk), Enabled: true, ConfigCiphertext: targetCipher, ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("create target: %v", err)
	}
	task := &model.BackupTask{Name: "verify-test", Type: "file", Enabled: true, SourcePath: sourceDir, StorageTargetID: 1, NodeID: 0, RetentionDays: 30, Compression: "gzip", MaxBackups: 10, LastStatus: "idle"}
	if err := tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("create task: %v", err)
	}

	logHub := backup.NewLogHub()
	runnerRegistry := backup.NewRegistry(backup.NewFileRunner(), backup.NewSQLiteRunner(), backup.NewMySQLRunner(nil), backup.NewPostgreSQLRunner(nil))
	storageRegistry := storage.NewRegistry(storageRclone.NewLocalDiskFactory())
	execution := NewBackupExecutionService(tasks, records, targets, storageRegistry, runnerRegistry, logHub, nil, cipher, nil, baseDir, 2, 10, "")
	verify := NewVerificationService(verifications, records, tasks, targets, nodes, storageRegistry, backup.NewLogHub(), cipher, baseDir, 2)

	return &verifyTestHarness{verify: verify, execution: execution, records: records, storageDir: storageDir}
}

// runVerify 同步执行一次验证并返回终态记录。
func (h *verifyTestHarness) runVerify(t *testing.T, backupRecordID uint) *VerificationRecordDetail {
	t.Helper()
	ctx := context.Background()
	done := make(chan struct{})
	h.verify.async = func(job func(context.Context)) bool {
		go func() { job(context.Background()); close(done) }()
		return true
	}
	detail, err := h.verify.Start(ctx, backupRecordID, "quick", "tester")
	if err != nil {
		t.Fatalf("verify Start: %v", err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("verify did not complete in time")
	}
	final, err := h.verify.Get(ctx, detail.ID)
	if err != nil {
		t.Fatalf("verify Get: %v", err)
	}
	return final
}

func TestVerificationServiceSupervisorCancellationFinalizesRecord(t *testing.T) {
	h := newVerifyTestHarness(t)
	backupDetail, err := h.execution.RunTaskByIDSync(context.Background(), 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}

	supervisor := lifecycle.NewSupervisor(context.Background())
	h.verify.SetBackgroundRunner(supervisor)
	// Occupy the only available execution path before cancellation so the test
	// deterministically exercises cancellation while queued.
	for i := 0; i < cap(h.verify.semaphore); i++ {
		h.verify.semaphore <- struct{}{}
	}
	detail, err := h.verify.Start(context.Background(), backupDetail.ID, model.VerificationModeQuick, "tester")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := supervisor.Shutdown(waitCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	for i := 0; i < cap(h.verify.semaphore); i++ {
		<-h.verify.semaphore
	}

	final, err := h.verify.Get(context.Background(), detail.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if final.Status != model.VerificationRecordStatusFailed {
		t.Fatalf("status = %q, want failed", final.Status)
	}
	if final.CompletedAt == nil {
		t.Fatal("canceled verification was not finalized")
	}
	if !strings.Contains(strings.ToLower(final.ErrorMessage), "canceled") {
		t.Fatalf("error message = %q, want cancellation", final.ErrorMessage)
	}
}

// TestVerificationService_Success 覆盖正常路径：对一个有效（gzip 压缩）的备份做验证应通过。
// 同时回归保护 #77——新增的 SHA-256 校验不得误伤合法的压缩备份。
func TestVerificationService_Success(t *testing.T) {
	h := newVerifyTestHarness(t)
	bus := NewEventBroadcaster()
	events, closeEvents := bus.Subscribe(2)
	defer closeEvents()
	h.verify.SetBroadcaster(bus)
	backupDetail, err := h.execution.RunTaskByIDSync(context.Background(), 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}
	if backupDetail.Status != "success" {
		t.Fatalf("expected backup success, got %s", backupDetail.Status)
	}

	final := h.runVerify(t, backupDetail.ID)
	if final.Status != model.VerificationRecordStatusSuccess {
		t.Fatalf("expected verify success, got %s (err=%s)", final.Status, final.ErrorMessage)
	}
	if len(events) != 1 {
		t.Fatalf("expected one verification event, got %d", len(events))
	}
	if event := <-events; event.Type != "verify_success" || event.Fields["verifyId"] != final.ID || event.Fields["backupRecordId"] != backupDetail.ID || len(event.Fields) != 3 {
		t.Fatalf("unexpected verification event: %+v", event)
	}
}

// TestVerificationService_RejectsCorruptedBackup 验证 #77 的完整性校验：
// 存储对象被损坏时验证必须失败并给出 checksum 失败信息。
func TestVerificationService_RejectsCorruptedBackup(t *testing.T) {
	h := newVerifyTestHarness(t)
	backupDetail, err := h.execution.RunTaskByIDSync(context.Background(), 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync: %v", err)
	}
	if backupDetail.Status != "success" {
		t.Fatalf("expected backup success, got %s", backupDetail.Status)
	}

	// 破坏已存储的备份对象，使其 SHA-256 与记录不符。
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

	final := h.runVerify(t, backupDetail.ID)
	if final.Status != model.VerificationRecordStatusFailed {
		t.Fatalf("expected verify to FAIL on corrupted backup, got %s", final.Status)
	}
	if !strings.Contains(final.ErrorMessage, "完整性校验失败") && !strings.Contains(final.ErrorMessage, "SHA-256") {
		t.Fatalf("expected checksum failure message, got %q", final.ErrorMessage)
	}
}

func TestDeepFileVerificationRestoresOnlyToSandbox(t *testing.T) {
	for _, mode := range []string{model.BackupModeFull, model.BackupModeDifferential, model.BackupModeRepository} {
		t.Run(mode, func(t *testing.T) {
			h := newVerifyTestHarness(t)
			ctx := context.Background()
			h.verify.async = func(job func(context.Context)) bool { job(ctx); return true }
			task, err := h.verify.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			task.BackupMode = mode
			if err := h.verify.tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			create := func() *BackupRecordDetail {
				result, err := h.execution.RunTaskByIDSync(ctx, 1)
				if err != nil || result.Status != "success" {
					t.Fatalf("backup: %+v %v", result, err)
				}
				return result
			}
			readOnly := filepath.Join(task.SourcePath, "release")
			if err := os.Mkdir(readOnly, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(readOnly, "index"), []byte("release"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(readOnly, 0o550); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(readOnly)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Chmod(readOnly, 0o700); err != nil {
					t.Error(err)
				}
			})
			if err := os.Symlink("./index.html", filepath.Join(task.SourcePath, "current")); err != nil {
				t.Fatal(err)
			}
			changedType := filepath.Join(task.SourcePath, "kind")
			if err := os.Mkdir(changedType, 0o750); err != nil {
				t.Fatal(err)
			}
			full := create()
			selected := full
			name := filepath.Join(task.SourcePath, "index.html")
			if mode == model.BackupModeDifferential {
				if err := os.Remove(changedType); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(changedType, []byte("now a file"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(name, []byte("revision 2"), 0600); err != nil {
					t.Fatal(err)
				}
				selected = create()
				if selected.BaseRecordID != full.ID {
					t.Fatal("no full baseline")
				}
			}
			if err := os.WriteFile(name, []byte("active"), 0600); err != nil {
				t.Fatal(err)
			}
			clients := trackLocalProviders(h.verify.storageRegistry)
			got, err := h.verify.Start(ctx, selected.ID, "deep", "operator")
			if mode == model.BackupModeDifferential {
				clients.checkReleased(t, 2)
			} else {
				clients.checkReleased(t, 1)
			}
			if err != nil || got.Status != "success" || !strings.Contains(got.Summary, "已核对") || !strings.Contains(got.LogContent, "deep") {
				t.Fatalf("deep verification: %+v %v", got, err)
			}
			if content, err := os.ReadFile(name); err != nil || string(content) != "active" {
				t.Fatalf("source changed: %q %v", content, err)
			}
			if info, err := os.Stat(readOnly); err != nil || info.Mode().Perm() != before.Mode().Perm() {
				t.Fatalf("source permissions changed: %v %v", info, err)
			}
			if dirs, err := filepath.Glob(filepath.Join(h.verify.tempDir, "verify-*")); err != nil || len(dirs) != 0 {
				t.Fatalf("leaked sandbox: %v %v", dirs, err)
			}
			if mode == model.BackupModeDifferential {
				if err := os.WriteFile(filepath.Join(h.storageDir, full.StoragePath), []byte("corrupt"), 0600); err != nil {
					t.Fatal(err)
				}
				got, err = h.verify.Start(ctx, selected.ID, "deep", "operator")
				if err != nil || got.Status != "failed" || !strings.Contains(got.ErrorMessage, "完整性校验失败") {
					t.Fatalf("did not reject corrupt baseline: %+v %v", got, err)
				}
			}
		})
	}
}

func TestCompareRestoredFilesDetectsInconsistencies(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	item := backup.ManifestEntry{Path: "index", Size: 5}
	for _, entries := range [][]backup.ManifestEntry{nil, {{Path: "index", Size: 4}}, {{Path: "index", IsDir: true}}, {item, item}, {item, {Path: "missing"}}} {
		if err := compareRestoredFiles(context.Background(), dir, backup.Manifest{Entries: entries}); err == nil {
			t.Fatalf("accepted invalid manifest %+v", entries)
		}
	}
}

func TestVerificationModesMatchTaskAndManualOptions(t *testing.T) {
	for _, tc := range []struct {
		kind, mode  string
		pitr, valid bool
	}{
		{"file", "deep", false, true}, {"sqlite", "deep", false, true}, {"mysql", "quick", false, true},
		{"saphana", "quick", false, true}, {"postgresql", "deep", false, false},
		{"mysql", "quick", true, false}, {"mongodb", "quick", false, false}, {"sqlserver", "quick", false, false},
	} {
		err := validateVerificationMode(tc.kind, tc.mode, tc.pitr)
		if (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
		input := BackupTaskUpsertInput{Type: tc.kind, VerifyEnabled: true, VerifyMode: tc.mode, ExtraConfig: map[string]any{"mysqlPitr": tc.pitr}, DBHost: "localhost", DBPort: 3000, DBUser: "user", DBName: "test", DBPath: "/db", SourcePath: "/source"}
		if err := validateTaskTypeSpecificFields(input, false); (err == nil) != tc.valid {
			t.Fatalf("schedule %+v: %v", tc, err)
		}
	}
}

func TestDeepSQLiteVerificationChecksReadOnlyCopy(t *testing.T) {
	ctx := context.Background()
	h := newVerifyTestHarness(t)
	h.verify.async = func(job func(context.Context)) bool { job(ctx); return true }
	task, err := h.verify.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.Type = model.BackupTaskTypeSQLite
	task.DBPath = filepath.Join(t.TempDir(), "演练 #1.db")
	db, err := sql.Open(sqlite.DriverName, task.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE sample(name TEXT UNIQUE)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sample VALUES ('keep')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(task.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backup.VerifySQLiteIntegrity(ctx, task.DBPath); err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(task.DBPath); err != nil || !bytes.Equal(before, after) {
		t.Fatal("verification modified the input")
	}
	if err := h.verify.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	source, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || source.Status != "success" {
		t.Fatalf("backup: %+v %v", source, err)
	}
	// 保留有效文件头并截断数据库的末页，快速文件头校验无法发现。
	if err := os.Truncate(task.DBPath, int64(len(before)/2)); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.VerifySQLiteFile(task.DBPath); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.VerifySQLiteIntegrity(ctx, task.DBPath); err == nil {
		t.Fatal("accepted a truncated database")
	}
	got, err := h.verify.Start(ctx, source.ID, "deep", "operator")
	if err != nil || got.Status != "success" || !strings.Contains(got.Summary, "SQLite 完整性检查通过") {
		t.Fatalf("isolated check: %+v %v", got, err)
	}
}

func TestVerificationUsesOriginalArchiveAfterTaskEdit(t *testing.T) {
	h := newVerifyTestHarness(t)
	ctx := t.Context()
	h.verify.async = func(job func(context.Context)) bool { job(ctx); return true }
	record, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || record.Status != "success" {
		t.Fatalf("backup: %v", err)
	}
	task, err := h.verify.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.Type = "mongodb"
	task.DBName = "sales"
	if err := h.verify.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"quick", "deep"} {
		got, err := h.verify.Start(ctx, record.ID, mode, "tester")
		if err != nil || got.Status != "success" {
			t.Fatalf("verification %s: %+v %v", mode, got, err)
		}
	}
	current, err := h.verify.tasks.FindByID(ctx, 1)
	if err != nil || current.Type != "mongodb" {
		t.Fatalf("modified live task: %v", err)
	}
}

func TestCompareRestoredLinksChecksTargetWithoutReadingIt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("target", filepath.Join(dir, "current")); err != nil {
		t.Fatal(err)
	}
	item := backup.ManifestEntry{Path: "current", LinkTarget: "./target"}
	if err := compareRestoredFiles(t.Context(), dir, backup.Manifest{Entries: []backup.ManifestEntry{item}}); err != nil {
		t.Fatal(err)
	}
	item.LinkTarget = "another"
	if err := compareRestoredFiles(t.Context(), dir, backup.Manifest{Entries: []backup.ManifestEntry{item}}); err == nil {
		t.Fatal("accepted wrong link target")
	}
}
