package service

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"backupx/server/internal/backup"
	backupretention "backupx/server/internal/backup/retention"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
	"github.com/glebarez/sqlite"
)

type captureBackupResult struct{ record *model.BackupRecord }

func (c *captureBackupResult) NotifyBackupResult(_ context.Context, event BackupExecutionNotification) error {
	c.record = event.Record
	return nil
}

func TestBackupNoticeUsesPersistedDuration(t *testing.T) {
	s, _, _, _, _, _, _ := newExecutionTestServices(t)
	notice := &captureBackupResult{}
	s.notifier = notice
	now := time.Now().UTC()
	s.now = func() time.Time {
		now = now.Add(17*time.Second + 450*time.Millisecond)
		return now
	}
	record, err := s.RunTaskByIDSync(t.Context(), 1)
	if err != nil || record.DurationSeconds != 17 {
		t.Fatalf("record: %+v %v", record, err)
	}
	got := notice.record
	if got == nil || got.ID != record.ID || got.DurationSeconds != record.DurationSeconds ||
		got.CompletedAt == nil || !got.CompletedAt.Equal(*record.CompletedAt) ||
		got.LogContent != "" || got.Manifest != "" {
		t.Fatalf("unexpected notification: %+v", got)
	}
}

type testStorageFactory struct {
	providers map[string]*testStorageProvider
}

func (f *testStorageFactory) Type() storage.ProviderType {
	return "test_storage"
}

func (f *testStorageFactory) SensitiveFields() []string { return nil }

func (f *testStorageFactory) New(_ context.Context, config map[string]any) (storage.StorageProvider, error) {
	name, _ := config["name"].(string)
	provider := f.providers[name]
	if provider == nil {
		return nil, fmt.Errorf("unknown provider %q", name)
	}
	return provider, nil
}

type testStorageProvider struct {
	name        string
	failUpload  bool
	blockUpload <-chan struct{}
	onUpload    func()
	onShutdown  func()
	objects     map[string][]byte
}

func (p *testStorageProvider) Shutdown(context.Context) error {
	if p.onShutdown != nil {
		p.onShutdown()
	}
	return nil
}

func (p *testStorageProvider) Type() storage.ProviderType { return "test_storage" }
func (p *testStorageProvider) TestConnection(context.Context) error {
	return nil
}
func (p *testStorageProvider) Upload(_ context.Context, objectKey string, reader io.Reader, _ int64, _ map[string]string) error {
	if p.blockUpload != nil {
		<-p.blockUpload
	}
	if p.onUpload != nil {
		p.onUpload()
	}
	if p.failUpload {
		return fmt.Errorf("upload failed for %s", p.name)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	if p.objects == nil {
		p.objects = map[string][]byte{}
	}
	p.objects[objectKey] = data
	return nil
}
func (p *testStorageProvider) Download(_ context.Context, objectKey string) (io.ReadCloser, error) {
	data, ok := p.objects[objectKey]
	if !ok {
		return nil, fmt.Errorf("object %s not found", objectKey)
	}
	return io.NopCloser(strings.NewReader(string(data))), nil
}
func (p *testStorageProvider) Delete(_ context.Context, objectKey string) error {
	delete(p.objects, objectKey)
	return nil
}
func (p *testStorageProvider) List(context.Context, string) ([]storage.ObjectInfo, error) {
	return nil, nil
}

func newExecutionTestServices(t *testing.T, nodes ...*model.Node) (*BackupExecutionService, *BackupRecordService, repository.BackupTaskRepository, repository.StorageTargetRepository, repository.BackupRecordRepository, string, string) {
	t.Helper()
	baseDir := t.TempDir()
	storageDir := filepath.Join(baseDir, "storage")
	sourceDir := filepath.Join(baseDir, "source")
	if err := os.MkdirAll(sourceDir, 0o755); err != nil {
		t.Fatalf("MkdirAll returned error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	db := newServiceTestDatabase(t)
	if err := repository.NewNodeRepository(db).BatchCreate(t.Context(), nodes); err != nil {
		t.Fatal(err)
	}
	cipher := codec.NewConfigCipher("execution-secret")
	tasks := repository.NewBackupTaskRepository(db)
	targets := repository.NewStorageTargetRepository(db)
	records := repository.NewBackupRecordRepository(db)
	configCiphertext, err := cipher.EncryptJSON(map[string]any{"basePath": storageDir})
	if err != nil {
		t.Fatalf("EncryptJSON returned error: %v", err)
	}
	if err := targets.Create(context.Background(), &model.StorageTarget{Name: "local", Type: string(storage.ProviderTypeLocalDisk), Enabled: true, ConfigCiphertext: configCiphertext, ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("Create storage target returned error: %v", err)
	}
	if err := tasks.Create(context.Background(), &model.BackupTask{Name: "site-files", Type: "file", Enabled: true, SourcePath: sourceDir, StorageTargetID: 1, RetentionDays: 30, Compression: "gzip", MaxBackups: 10, LastStatus: "idle"}); err != nil {
		t.Fatalf("Create backup task returned error: %v", err)
	}
	logHub := backup.NewLogHub()
	runnerRegistry := backup.NewRegistry(backup.NewFileRunner(), backup.NewMySQLRunner(nil), backup.NewSQLiteRunner(), backup.NewPostgreSQLRunner(nil))
	storageRegistry := storage.NewRegistry(storageRclone.NewLocalDiskFactory())
	retentionService := backupretention.NewService(records)
	tempDir := filepath.Join(baseDir, "tmp")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatalf("MkdirAll tempDir returned error: %v", err)
	}
	executionService := NewBackupExecutionService(tasks, records, targets, storageRegistry, runnerRegistry, logHub, retentionService, cipher, nil, tempDir, 2, 10, "")
	recordService := NewBackupRecordService(records, executionService, logHub)
	return executionService, recordService, tasks, targets, records, sourceDir, storageDir
}

func TestBackupExecutionServiceIsolatesArtifactsInSameSecond(t *testing.T) {
	execution, _, _, _, _, sourceDir, storageDir := newExecutionTestServices(t)
	now := time.Now().UTC().Truncate(time.Second)
	execution.now = func() time.Time { return now }
	objects := make(map[string]string)
	for i := 0; i < 2; i++ {
		if err := os.WriteFile(filepath.Join(sourceDir, "sample.txt"), []byte{byte(i)}, 0o600); err != nil {
			t.Fatal(err)
		}
		record, err := execution.RunTaskByIDSync(context.Background(), 1)
		if err != nil || record.Status != model.BackupRecordStatusSuccess {
			t.Fatalf("backup #%d: %v", i, err)
		}
		if record.StoragePath != backup.BuildRecordStorageKey("file", now, record.ID, record.FileName) {
			t.Fatalf("path is not scoped to record #%d: %s", record.ID, record.StoragePath)
		}
		objects[record.StoragePath] = record.Checksum
	}
	if len(objects) != 2 {
		t.Fatal("same-second records reused an object path")
	}
	for key, want := range objects {
		if sum, err := fileSHA256(filepath.Join(storageDir, filepath.FromSlash(key))); err != nil || sum != want {
			t.Fatalf("stored bytes no longer match their record: %v", err)
		}
	}
}

func TestBackupExecutionServiceRunTaskByIDSync(t *testing.T) {
	executionService, _, _, _, records, _, storageDir := newExecutionTestServices(t)
	bus := NewEventBroadcaster()
	executionService.SetBroadcaster(bus)
	stream, cancel := bus.Subscribe(2)
	defer cancel()
	detail, err := executionService.RunTaskByIDSync(context.Background(), 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync returned error: %v", err)
	}
	if detail.Status != "success" || detail.StoragePath == "" {
		t.Fatalf("unexpected record detail: %#v", detail)
	}
	stored, err := records.FindByID(context.Background(), detail.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	if stored == nil || stored.Status != "success" {
		t.Fatalf("unexpected stored record: %#v", stored)
	}
	if _, err := os.Stat(filepath.Join(storageDir, filepath.FromSlash(detail.StoragePath))); err != nil {
		t.Fatalf("expected artifact in local storage: %v", err)
	}
	if len(stream) != 1 {
		t.Fatalf("expected one completion event, got %d", len(stream))
	}
	event := <-stream
	if event.Type != model.NotificationEventBackupSuccess || event.Body != stored.Task.Name ||
		event.Fields["recordId"] != detail.ID || event.Fields["taskId"] != stored.TaskID || len(event.Fields) != 2 {
		t.Fatalf("unexpected backup event: %+v", event)
	}
}

type baselineProbe struct {
	backup.BackupRunner
	check func()
}

func (p baselineProbe) Run(ctx context.Context, spec backup.TaskSpec, writer backup.LogWriter) (*backup.RunResult, error) {
	p.check()
	return p.BackupRunner.Run(ctx, spec, writer)
}

func TestDifferentialProtectsBaselineBeforePackaging(t *testing.T) {
	service, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.BackupMode = model.BackupModeDifferential
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	full, err := service.RunTaskByIDSync(ctx, 1)
	if err != nil || full.Status != "success" {
		t.Fatalf("full: %+v, %v", full, err)
	}
	checked := false
	service.runnerRegistry.Register(baselineProbe{backup.NewFileRunner(), func() {
		checked = true
		n, err := records.CountDependentDifferentials(ctx, full.ID)
		if err != nil || n != 1 {
			t.Fatalf("missing dependency at runner start: %d, %v", n, err)
		}
		if err := service.DeleteRecord(ctx, full.ID); err == nil {
			t.Fatal("deleted active baseline")
		}
	}})
	diff, err := service.RunTaskByIDSync(ctx, 1)
	if err != nil || !checked || diff.Status != "success" || diff.BaseRecordID != full.ID || diff.BackupKind != "differential" {
		t.Fatalf("diff: %+v, %v", diff, err)
	}
}

type dependentProbe func(context.Context, uint) ([]uint, error)

func (probe dependentProbe) TriggerDependents(ctx context.Context, id uint) ([]uint, error) {
	return probe(ctx, id)
}

func TestBackupExecutionServiceDispatchesDependentsAfterCommit(t *testing.T) {
	for _, mode := range []string{model.BackupKindFull, model.BackupKindRepository} {
		t.Run(mode, func(t *testing.T) {
			execution, _, tasks, _, records, _, _ := newExecutionTestServices(t)
			ctx := context.Background()
			task, err := tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			task.BackupMode = mode
			if err := tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			calls := 0
			execution.async = func(job func(context.Context)) bool { job(ctx); return true }
			execution.SetDependentsResolver(dependentProbe(func(ctx context.Context, id uint) ([]uint, error) {
				calls++
				sources, err := records.ListByTask(ctx, id)
				if err != nil || len(sources) != 1 || sources[0].Status != model.BackupRecordStatusSuccess || sources[0].StoragePath == "" {
					t.Fatalf("dependent saw an unfinished source: %+v %v", sources, err)
				}
				return nil, nil
			}))
			if _, err := execution.RunTaskByIDSync(ctx, task.ID); err != nil || calls != 1 {
				t.Fatalf("expected one dispatch, got %d: %v", calls, err)
			}
		})
	}
}

func TestBackupExecutionServiceRespectsFailureThresholdFromFirstRun(t *testing.T) {
	execution, _, _, _, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	task := &model.BackupTask{ID: 1, AlertOnConsecutiveFails: 2}
	started := time.Now().UTC()
	for index, step := range []struct {
		status string
		notify bool
	}{
		{"failed", false}, {"failed", true}, {"success", true},
		{"failed", false}, {"failed", true},
	} {
		record := &model.BackupRecord{
			TaskID: task.ID, StorageTargetID: 1, Status: step.status,
			StartedAt: started.Add(time.Duration(index) * time.Minute),
		}
		if err := records.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
		if got := execution.shouldNotify(ctx, task, record); got != step.notify {
			t.Fatalf("run %d: shouldNotify = %v, want %v", index+1, got, step.notify)
		}
	}
}

func TestDelayedNotificationUsesFailureStreakAtCompletion(t *testing.T) {
	execution, _, _, _, records, _, _ := newExecutionTestServices(t)
	task := &model.BackupTask{ID: 1, AlertOnConsecutiveFails: 2}
	started := time.Now().UTC()
	var failures []*model.BackupRecord
	for _, status := range []string{"failed", "failed", "running"} {
		record := &model.BackupRecord{TaskID: task.ID, StorageTargetID: 1, Status: status, StartedAt: started}
		if err := records.Create(t.Context(), record); err != nil {
			t.Fatal(err)
		}
		if status == "failed" {
			failures = append(failures, record)
		}
	}
	if execution.shouldNotify(t.Context(), task, failures[0]) || !execution.shouldNotify(t.Context(), task, failures[1]) {
		t.Fatal("a later run changed the previous notification threshold")
	}
}

func TestBackupExecutionServiceSQLiteBackupRemainsFull(t *testing.T) {
	executionService, _, tasks, _, records, sourceDir, _ := newExecutionTestServices(t)
	dbPath := filepath.Join(sourceDir, "finance.db")
	db, err := sql.Open(sqlite.DriverName, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, execErr := db.ExecContext(t.Context(), "CREATE TABLE finance(amount INTEGER)")
	if err := errors.Join(execErr, db.Close()); err != nil {
		t.Fatal(err)
	}
	task := &model.BackupTask{
		Name: "finance-db", Type: model.BackupTaskTypeSQLite, Enabled: true,
		DBPath: dbPath, StorageTargetID: 1, RetentionDays: 30,
		Compression: "none", MaxBackups: 10, LastStatus: "idle",
	}
	if err := tasks.Create(context.Background(), task); err != nil {
		t.Fatalf("Create sqlite task returned error: %v", err)
	}

	detail, err := executionService.RunTaskByIDSync(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("RunTaskByIDSync sqlite returned error: %v", err)
	}
	stored, err := records.FindByID(context.Background(), detail.ID)
	if err != nil {
		t.Fatalf("FindByID sqlite record returned error: %v", err)
	}
	if stored == nil || stored.Status != model.BackupRecordStatusSuccess || stored.BackupKind != model.BackupKindFull {
		t.Fatalf("expected sqlite backup kind full, got %#v", stored)
	}
}

func TestBackupExecutionServiceRepositoryModeRoundTrip(t *testing.T) {
	executionService, recordService, tasks, _, records, sourceDir, storageDir := newExecutionTestServices(t)
	executionService.records = &backupRecordUpdateObserver{
		BackupRecordRepository: records,
		onUpdate: func(record *model.BackupRecord) {
			if record.Status == model.BackupRecordStatusSuccess &&
				(record.BackupKind != model.BackupKindRepository || record.Manifest == "" || record.StorageUploadResults == "") {
				t.Errorf("successful repository record published without recovery metadata: kind=%q manifest=%t uploads=%t",
					record.BackupKind, record.Manifest != "", record.StorageUploadResults != "")
			}
		},
	}
	ctx := context.Background()
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task returned error: %v", err)
	}
	task.BackupMode = model.BackupModeRepository
	task.Compression = "zstd"
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatalf("Update repository task returned error: %v", err)
	}
	large := make([]byte, 4<<20)
	for index := range large {
		large[index] = byte((index * 31) % 251)
	}
	largePath := filepath.Join(sourceDir, "large.bin")
	clients := trackLocalProviders(executionService.storageRegistry)
	if err := os.WriteFile(largePath, large, 0o640); err != nil {
		t.Fatalf("write large fixture: %v", err)
	}

	first, err := executionService.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatalf("first repository backup returned error: %v", err)
	}
	if first.Status != model.BackupRecordStatusSuccess || first.BackupKind != model.BackupKindRepository {
		t.Fatalf("unexpected first repository record: %#v", first)
	}
	if !strings.HasPrefix(first.StoragePath, ".backupx/repository/v1/snapshots/") {
		t.Fatalf("unexpected repository snapshot path: %s", first.StoragePath)
	}

	large[2<<20] ^= 0xff
	if err := os.WriteFile(largePath, large, 0o640); err != nil {
		t.Fatalf("modify large fixture: %v", err)
	}
	second, err := executionService.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatalf("second repository backup returned error: %v", err)
	}
	clients.checkReleased(t, 2)
	stored, err := records.FindByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("FindByID repository record returned error: %v", err)
	}
	if stored == nil || stored.BackupKind != model.BackupKindRepository || stored.Manifest == "" {
		t.Fatalf("repository metadata was not persisted: %#v", stored)
	}

	download, err := recordService.Download(ctx, second.ID)
	if err != nil {
		t.Fatalf("export repository snapshot returned error: %v", err)
	}
	exported, readErr := io.ReadAll(download.Reader)
	closeErr := download.Reader.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read repository export: read=%v close=%v", readErr, closeErr)
	}
	if len(exported) == 0 || int64(len(exported)) != download.Size || !strings.HasSuffix(download.FileName, ".tar") {
		t.Fatalf("unexpected repository export: name=%s size=%d", download.FileName, len(exported))
	}

	if err := recordService.Delete(ctx, first.ID); err != nil {
		t.Fatalf("delete first repository record: %v", err)
	}
	if err := recordService.Delete(ctx, second.ID); err != nil {
		t.Fatalf("delete second repository record: %v", err)
	}
	packRoot := filepath.Join(storageDir, filepath.FromSlash(".backupx/repository/v1/packs"))
	remainingPacks := 0
	if err := filepath.Walk(packRoot, func(_ string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info != nil && !info.IsDir() {
			remainingPacks++
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect repository packs: %v", err)
	}
	if remainingPacks != 0 {
		t.Fatalf("repository prune left %d packs after deleting all snapshots", remainingPacks)
	}
}

type backupRecordUpdateObserver struct {
	repository.BackupRecordRepository
	onUpdate func(*model.BackupRecord)
}

func (r *backupRecordUpdateObserver) FinalizeRunning(ctx context.Context, record *model.BackupRecord) (bool, error) {
	r.onUpdate(record)
	return r.BackupRecordRepository.FinalizeRunning(ctx, record)
}

func TestBackupExecutionServiceNodePoolSelectionDoesNotPersistTaskNodeID(t *testing.T) {
	nodeRepo := &nodeRepoStub{nodes: []model.Node{
		{ID: 10, Name: "edge-a", Token: "edge-a-token", Status: model.NodeStatusOnline, Labels: "prod,db"},
		{ID: 11, Name: "edge-b", Token: "edge-b-token", Status: model.NodeStatusOnline, Labels: "prod,db"},
	}}
	executionService, _, tasks, _, records, _, _ := newExecutionTestServices(t, &nodeRepo.nodes[0], &nodeRepo.nodes[1])
	ctx := t.Context()
	dispatcher := &fakeDispatcher{}
	executionService.SetClusterDependencies(nodeRepo, dispatcher)

	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	task.NodeID = 0
	task.NodePoolTag = "db"
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatalf("Update task returned error: %v", err)
	}

	detail, err := executionService.RunTaskByID(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByID returned error: %v", err)
	}
	storedTask, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID after run returned error: %v", err)
	}
	if storedTask.NodeID != 0 {
		t.Fatalf("expected pooled task NodeID to remain 0, got %d", storedTask.NodeID)
	}
	if storedTask.NodePoolTag != "db" {
		t.Fatalf("expected pooled task tag to remain db, got %q", storedTask.NodePoolTag)
	}
	storedRecord, err := records.FindByID(ctx, detail.ID)
	if err != nil {
		t.Fatalf("FindByID record returned error: %v", err)
	}
	if storedRecord == nil || storedRecord.NodeID != 10 {
		t.Fatalf("expected record to keep selected node 10, got %#v", storedRecord)
	}
	calls := dispatcher.snapshot()
	if len(calls) != 1 || calls[0].NodeID != 10 || calls[0].CmdType != model.AgentCommandTypeRunTask {
		t.Fatalf("unexpected dispatcher calls: %#v", calls)
	}
}

func TestBackupExecutionServiceRejectsDuplicateRunningTask(t *testing.T) {
	executionService, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()

	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task returned error: %v", err)
	}
	startedAt := time.Now().UTC()
	running := &model.BackupRecord{
		TaskID:          task.ID,
		StorageTargetID: task.StorageTargetID,
		NodeID:          0,
		Status:          model.BackupRecordStatusRunning,
		StartedAt:       startedAt,
	}
	if err := records.Create(ctx, running); err != nil {
		t.Fatalf("Create running record returned error: %v", err)
	}

	_, err = executionService.RunTaskByIDSync(ctx, task.ID)
	if err == nil || !strings.Contains(err.Error(), "正在运行") {
		t.Fatalf("expected duplicate running task to be rejected, got %v", err)
	}
	items, err := records.List(ctx, repository.BackupRecordListOptions{Status: model.BackupRecordStatusRunning})
	if err != nil {
		t.Fatalf("List running records returned error: %v", err)
	}
	if len(items) != 1 || items[0].ID != running.ID {
		t.Fatalf("expected only the original running record, got %#v", items)
	}
}

func TestBackupExecutionServiceDoesNotAccessUnknownNodesDisk(t *testing.T) {
	execution, _, _, _, records, _, storageDir := newExecutionTestServices(t)
	ctx := context.Background()
	execution.SetClusterDependencies(&nodeRepoStub{}, &fakeDispatcher{})
	record := &model.BackupRecord{
		TaskID: 1, StorageTargetID: 1, NodeID: 99, Status: model.BackupRecordStatusSuccess,
		StoragePath: "same-name.tar", StartedAt: time.Now().UTC(),
	}
	if err := records.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(storageDir, record.StoragePath)
	if err := os.MkdirAll(storageDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("not from node 99"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := execution.DownloadRecord(ctx, record.ID); err == nil || !strings.Contains(err.Error(), "#99") {
		t.Fatalf("expected missing node to block local read: %v", err)
	}
	if err := execution.DeleteRecord(ctx, record.ID); err == nil || !strings.Contains(err.Error(), "#99") {
		t.Fatalf("expected missing node to block local deletion: %v", err)
	}
	if data, err := os.ReadFile(local); err != nil || string(data) != "not from node 99" {
		t.Fatalf("unrelated file was changed: %v", err)
	}
	if stored, err := records.FindByID(ctx, record.ID); err != nil || stored == nil {
		t.Fatalf("record should have been retained: %v", err)
	}
}

func TestBackupAccessKeepsDownloadsAndRetentionLocksSafe(t *testing.T) {
	execution, records, _, _, repo, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	backup, err := execution.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	unlock := repo.TryRemove(backup.ID)
	if unlock == nil {
		t.Fatal("cannot reserve deletion")
	}
	if _, err := records.SetLock(ctx, backup.ID, true); err == nil {
		t.Fatal("locked a record already being deleted")
	}
	if _, err := records.Download(ctx, backup.ID); err == nil {
		t.Fatal("downloaded a record already being deleted")
	}
	unlock()
	download, err := records.Download(ctx, backup.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := records.Delete(ctx, backup.ID); err == nil {
		t.Fatal("deleted active download")
	}
	n, readErr := io.Copy(io.Discard, download.Reader)
	if err := errors.Join(readErr, download.Reader.Close()); err != nil || n != backup.FileSize {
		t.Fatalf("download: %d, %v", n, err)
	}
	clients := trackLocalProviders(execution.storageRegistry)
	if err := records.Delete(ctx, backup.ID); err != nil {
		t.Fatalf("delete after close: %v", err)
	}
	clients.checkReleased(t, 1)
	if _, err := records.Download(ctx, backup.ID); err == nil {
		t.Fatal("missing download returned data")
	}
	if release := repo.TryRemove(backup.ID); release == nil {
		t.Fatal("failed download leaked claim")
	} else {
		release()
	}
}

func TestBackupExecutionServiceDeleteRecordDispatchesRemoteLocalDiskCleanup(t *testing.T) {
	executionService, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	nodeRepo := &nodeRepoStub{nodes: []model.Node{
		{ID: 10, Name: "edge-a", Token: "edge-a-token", Status: model.NodeStatusOnline},
	}}
	dispatcher := &fakeDispatcher{}
	executionService.SetClusterDependencies(nodeRepo, dispatcher)

	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task returned error: %v", err)
	}
	completedAt := time.Now().UTC()
	record := &model.BackupRecord{
		TaskID:          task.ID,
		StorageTargetID: task.StorageTargetID,
		NodeID:          10,
		Status:          model.BackupRecordStatusSuccess,
		FileName:        "remote.tar.gz",
		StoragePath:     "file/2026/05/09/remote.tar.gz",
		StartedAt:       completedAt.Add(-time.Second),
		CompletedAt:     &completedAt,
	}
	if err := records.Create(ctx, record); err != nil {
		t.Fatalf("Create record returned error: %v", err)
	}

	if err := executionService.DeleteRecord(ctx, record.ID); err != nil {
		t.Fatalf("DeleteRecord returned error: %v", err)
	}
	deleted, err := records.FindByID(ctx, record.ID)
	if err != nil {
		t.Fatalf("FindByID record returned error: %v", err)
	}
	if deleted != nil {
		t.Fatalf("expected record deleted, got %#v", deleted)
	}
	calls := dispatcher.snapshot()
	if len(calls) != 1 {
		t.Fatalf("expected one dispatcher call, got %#v", calls)
	}
	if calls[0].NodeID != 10 || calls[0].CmdType != model.AgentCommandTypeDeleteStorageObject {
		t.Fatalf("unexpected dispatcher call: %#v", calls[0])
	}
	if calls[0].Payload["storagePath"] != record.StoragePath {
		t.Fatalf("expected storagePath %q, got %#v", record.StoragePath, calls[0].Payload)
	}
	if calls[0].Payload["targetType"] != string(storage.ProviderTypeLocalDisk) {
		t.Fatalf("expected local_disk targetType, got %#v", calls[0].Payload)
	}
	if _, ok := calls[0].Payload["targetConfig"].(map[string]any); !ok {
		t.Fatalf("expected targetConfig map, got %#v", calls[0].Payload["targetConfig"])
	}
}

func TestBackupExecutionServiceDownloadsMasterRelayedLocalDiskRecord(t *testing.T) {
	executionService, _, tasks, _, records, _, storageDir := newExecutionTestServices(t)
	ctx := context.Background()
	executionService.SetClusterDependencies(&nodeRepoStub{nodes: []model.Node{
		{ID: 10, Name: "edge-a", Token: "edge-a-token", Status: model.NodeStatusOnline},
	}}, &fakeDispatcher{})
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task returned error: %v", err)
	}
	storagePath := "file/2026/05/09/relayed.tar"
	artifactPath := filepath.Join(storageDir, filepath.FromSlash(storagePath))
	if err := os.MkdirAll(filepath.Dir(artifactPath), 0o755); err != nil {
		t.Fatalf("MkdirAll artifact parent returned error: %v", err)
	}
	content := []byte("stored on Master")
	if err := os.WriteFile(artifactPath, content, 0o600); err != nil {
		t.Fatalf("WriteFile artifact returned error: %v", err)
	}
	completedAt := time.Now().UTC()
	record := &model.BackupRecord{
		TaskID:              task.ID,
		StorageTargetID:     task.StorageTargetID,
		NodeID:              10,
		Status:              model.BackupRecordStatusSuccess,
		FileName:            "relayed.tar",
		FileSize:            int64(len(content)),
		StoragePath:         storagePath,
		StorageTransferMode: storage.TransferModeMasterRelay,
		StartedAt:           completedAt.Add(-time.Second),
		CompletedAt:         &completedAt,
	}
	if err := records.Create(ctx, record); err != nil {
		t.Fatalf("Create record returned error: %v", err)
	}

	download, err := executionService.DownloadRecord(ctx, record.ID)
	if err != nil {
		t.Fatalf("DownloadRecord returned error: %v", err)
	}
	got, readErr := io.ReadAll(download.Reader)
	closeErr := download.Reader.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read relayed artifact: read=%v close=%v", readErr, closeErr)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("downloaded content = %q, want %q", got, content)
	}
}

func TestBackupExecutionServiceRecordsFirstSuccessfulStorageTarget(t *testing.T) {
	executionService, _, tasks, targets, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	second := &testStorageProvider{name: "second", objects: map[string][]byte{}}
	executionService.storageRegistry = storage.NewRegistry(&testStorageFactory{providers: map[string]*testStorageProvider{
		"second": second,
	}})
	cipher := codec.NewConfigCipher("execution-secret")
	firstConfig, err := cipher.EncryptJSON(map[string]any{"name": "missing"})
	if err != nil {
		t.Fatalf("EncryptJSON first returned error: %v", err)
	}
	secondConfig, err := cipher.EncryptJSON(map[string]any{"name": "second"})
	if err != nil {
		t.Fatalf("EncryptJSON second returned error: %v", err)
	}
	if err := targets.Create(ctx, &model.StorageTarget{Name: "first", Type: "test_storage", Enabled: true, ConfigCiphertext: firstConfig, ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("Create first target returned error: %v", err)
	}
	if err := targets.Create(ctx, &model.StorageTarget{Name: "second", Type: "test_storage", Enabled: true, ConfigCiphertext: secondConfig, ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("Create second target returned error: %v", err)
	}
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task returned error: %v", err)
	}
	task.StorageTargetID = 2
	task.StorageTargets = []model.StorageTarget{{ID: 2}, {ID: 3}}
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatalf("Update task returned error: %v", err)
	}

	detail, err := executionService.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync returned error: %v", err)
	}
	if detail.Status != model.BackupRecordStatusSuccess {
		t.Fatalf("expected success, got %#v", detail)
	}
	storedRecord, err := records.FindByID(ctx, detail.ID)
	if err != nil {
		t.Fatalf("FindByID record returned error: %v", err)
	}
	if storedRecord.StorageTargetID != 3 {
		t.Fatalf("expected record StorageTargetID to point at successful target 3, got %d", storedRecord.StorageTargetID)
	}
	if _, ok := second.objects[storedRecord.StoragePath]; !ok {
		t.Fatalf("expected object in successful provider at %q", storedRecord.StoragePath)
	}
}

func TestBackupExecutionServiceUploadRetryStopsWhenContextCancelled(t *testing.T) {
	executionService, _, tasks, targets, records, _, _ := newExecutionTestServices(t)
	ctx, cancel := context.WithCancel(context.Background())
	var cancelOnce sync.Once
	closed := 0
	failing := &testStorageProvider{
		name:       "failing",
		failUpload: true,
		onShutdown: func() { closed++ },
		onUpload: func() {
			cancelOnce.Do(cancel)
		},
	}
	executionService.storageRegistry = storage.NewRegistry(&testStorageFactory{providers: map[string]*testStorageProvider{
		"failing": failing,
	}})
	cipher := codec.NewConfigCipher("execution-secret")
	failingConfig, err := cipher.EncryptJSON(map[string]any{"name": "failing"})
	if err != nil {
		t.Fatalf("EncryptJSON returned error: %v", err)
	}
	if err := targets.Update(ctx, &model.StorageTarget{
		ID:               1,
		Name:             "local",
		Type:             "test_storage",
		Enabled:          true,
		ConfigCiphertext: failingConfig,
		ConfigVersion:    1,
		LastTestStatus:   "unknown",
	}); err != nil {
		t.Fatalf("Update target returned error: %v", err)
	}
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task returned error: %v", err)
	}
	startedAt := time.Now().UTC()
	record := &model.BackupRecord{
		TaskID:          task.ID,
		StorageTargetID: task.StorageTargetID,
		Status:          model.BackupRecordStatusRunning,
		StartedAt:       startedAt,
	}
	if err := records.Create(ctx, record); err != nil {
		t.Fatalf("Create record returned error: %v", err)
	}

	done := make(chan struct{})
	go func() {
		if err := executionService.executeTask(ctx, task, record.ID, startedAt); err != nil {
			t.Errorf("persist cancelled execution: %v", err)
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("expected cancelled upload retry to stop without waiting for backoff sleep")
	}
	if closed != 1 {
		t.Fatalf("cancelled upload released client %d times", closed)
	}
}

func TestBackupExecutionServiceReadsStorageUsageOnceForMultiTargetQuotaChecks(t *testing.T) {
	executionService, _, tasks, targets, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	first := &testStorageProvider{name: "first", objects: map[string][]byte{}}
	second := &testStorageProvider{name: "second", objects: map[string][]byte{}}
	executionService.storageRegistry = storage.NewRegistry(&testStorageFactory{providers: map[string]*testStorageProvider{
		"first":  first,
		"second": second,
	}})
	cipher := codec.NewConfigCipher("execution-secret")
	firstConfig, err := cipher.EncryptJSON(map[string]any{"name": "first"})
	if err != nil {
		t.Fatalf("EncryptJSON first returned error: %v", err)
	}
	secondConfig, err := cipher.EncryptJSON(map[string]any{"name": "second"})
	if err != nil {
		t.Fatalf("EncryptJSON second returned error: %v", err)
	}
	if err := targets.Update(ctx, &model.StorageTarget{ID: 1, Name: "local", Type: "test_storage", Enabled: true, ConfigCiphertext: firstConfig, ConfigVersion: 1, LastTestStatus: "unknown", QuotaBytes: 1 << 30}); err != nil {
		t.Fatalf("Update first target returned error: %v", err)
	}
	if err := targets.Create(ctx, &model.StorageTarget{Name: "second", Type: "test_storage", Enabled: true, ConfigCiphertext: secondConfig, ConfigVersion: 1, LastTestStatus: "unknown", QuotaBytes: 1 << 30}); err != nil {
		t.Fatalf("Create second target returned error: %v", err)
	}
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatalf("FindByID task returned error: %v", err)
	}
	task.StorageTargets = []model.StorageTarget{{ID: 1}, {ID: 2}}
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatalf("Update task returned error: %v", err)
	}
	executionService.records = &storageUsageCountingRecordRepo{BackupRecordRepository: records}

	detail, err := executionService.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatalf("RunTaskByIDSync returned error: %v", err)
	}
	if detail.Status != model.BackupRecordStatusSuccess {
		t.Fatalf("expected success, got %#v", detail)
	}
	countingRepo := executionService.records.(*storageUsageCountingRecordRepo)
	if countingRepo.usageCalls != 1 {
		t.Fatalf("expected StorageUsage to be called once for quota snapshot, got %d", countingRepo.usageCalls)
	}
	if len(first.objects) != 1 || len(second.objects) != 1 {
		t.Fatalf("expected both targets to receive upload, got first=%d second=%d", len(first.objects), len(second.objects))
	}
}

func TestBackupExecutionServiceContinuesWhenStorageUsageSnapshotFails(t *testing.T) {
	executionService, _, _, targets, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	provider := &testStorageProvider{name: "primary", objects: map[string][]byte{}}
	executionService.storageRegistry = storage.NewRegistry(&testStorageFactory{providers: map[string]*testStorageProvider{
		"primary": provider,
	}})
	cipher := codec.NewConfigCipher("execution-secret")
	configCiphertext, err := cipher.EncryptJSON(map[string]any{"name": "primary"})
	if err != nil {
		t.Fatalf("EncryptJSON returned error: %v", err)
	}
	if err := targets.Update(ctx, &model.StorageTarget{
		ID:               1,
		Name:             "local",
		Type:             "test_storage",
		Enabled:          true,
		ConfigCiphertext: configCiphertext,
		ConfigVersion:    1,
		LastTestStatus:   "unknown",
		QuotaBytes:       1 << 30,
	}); err != nil {
		t.Fatalf("Update target returned error: %v", err)
	}
	executionService.records = &storageUsageFailingRecordRepo{
		BackupRecordRepository: records,
		err:                    errStorageUsageFailed,
	}

	detail, err := executionService.RunTaskByIDSync(ctx, 1)
	if err != nil {
		t.Fatalf("RunTaskByIDSync returned error: %v", err)
	}
	if detail.Status != model.BackupRecordStatusSuccess {
		t.Fatalf("expected success despite soft quota usage snapshot error, got %#v", detail)
	}
	if len(provider.objects) != 1 {
		t.Fatalf("expected upload to proceed, got %d uploaded objects", len(provider.objects))
	}
}

type storageUsageCountingRecordRepo struct {
	repository.BackupRecordRepository
	mu         sync.Mutex
	usageCalls int
}

func (r *storageUsageCountingRecordRepo) StorageUsage(ctx context.Context) ([]repository.BackupStorageUsageItem, error) {
	r.mu.Lock()
	r.usageCalls++
	r.mu.Unlock()
	return r.BackupRecordRepository.StorageUsage(ctx)
}

type storageUsageFailingRecordRepo struct {
	repository.BackupRecordRepository
	err error
}

func (r *storageUsageFailingRecordRepo) StorageUsage(context.Context) ([]repository.BackupStorageUsageItem, error) {
	return nil, r.err
}

var errStorageUsageFailed = errors.New("storage usage failed")

func TestFinalizeRecordPreservesNewerTaskConfigAndPool(t *testing.T) {
	ctx := context.Background()
	execution, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	snapshot, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	// 本次运行选中 10 号节点，在运行期间管理员修改配置并暂停任务。
	snapshot.NodeID = 10
	start := time.Now().UTC()
	record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, NodeID: 10, Status: "running", StartedAt: start}
	if err := records.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	edited := *snapshot
	edited.NodeID, edited.NodePoolTag = 0, "east"
	edited.Enabled, edited.Name, edited.CronExpr = false, "paused", "0 5 * * *"
	if err := tasks.Update(ctx, &edited); err != nil {
		t.Fatal(err)
	}
	if err := execution.finalizeRecord(ctx, record.ID, start, model.BackupRecord{Status: model.BackupRecordStatusFailed}); err != nil {
		t.Fatal(err)
	}
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if task.NodeID != 0 || task.NodePoolTag != "east" || task.Enabled || task.Name != edited.Name || task.CronExpr != edited.CronExpr {
		t.Fatalf("execution overwrote edited task: node=%d pool=%q enabled=%v name=%q cron=%q", task.NodeID, task.NodePoolTag, task.Enabled, task.Name, task.CronExpr)
	}
	if task.LastStatus != model.BackupRecordStatusFailed || task.LastRunAt == nil || !task.LastRunAt.Equal(start) {
		t.Fatalf("run summary not saved: %s at %v", task.LastStatus, task.LastRunAt)
	}
}

func TestLateFinalizationKeepsNewerExecutionSummary(t *testing.T) {
	ctx := context.Background()
	svc, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	oldTime := time.Now().UTC().Add(-time.Hour)
	old := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "running", StartedAt: oldTime}
	latest := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", StartedAt: oldTime.Add(time.Minute)}
	for _, record := range []*model.BackupRecord{old, latest} {
		if err := records.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if err := tasks.UpdateRunStatus(ctx, latest); err != nil {
		t.Fatal(err)
	}
	if err := svc.finalizeRecord(ctx, old.ID, oldTime, model.BackupRecord{Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if task.LastRunAt == nil || !task.LastRunAt.Equal(latest.StartedAt) || task.LastStatus != "success" {
		t.Fatalf("stale execution replaced latest status: %s at %v", task.LastStatus, task.LastRunAt)
	}
	finalized, err := records.FindByID(ctx, old.ID)
	if err != nil || finalized.Status != "failed" {
		t.Fatalf("old execution lost terminal status: %v", err)
	}
}
