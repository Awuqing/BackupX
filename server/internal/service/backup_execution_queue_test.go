package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type executionSummaryWriteFailure struct {
	repository.BackupTaskRepository
	err error
}

func (r executionSummaryWriteFailure) UpdateRunStatus(ctx context.Context, record *model.BackupRecord) error {
	if record.Status == model.BackupRecordStatusRunning {
		return r.err
	}
	return r.BackupTaskRepository.UpdateRunStatus(ctx, record)
}

func TestBackupExecutionStartFailureReleasesTask(t *testing.T) {
	s, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	ctx := t.Context()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := s.RunTaskByID(canceled, 1)
	requireExecutionQueueError(t, err, "BACKUP_TASK_GET_FAILED")
	readErr := errors.New("summary unavailable")
	s.tasks = executionSummaryWriteFailure{tasks, readErr}
	_, err = s.RunTaskByID(ctx, 1)
	requireExecutionQueueError(t, err, "BACKUP_TASK_UPDATE_FAILED")
	if !errors.Is(err, readErr) {
		t.Fatalf("lost task update error: %v", err)
	}
	rows, err := records.ListByTask(ctx, 1)
	if err != nil || len(rows) != 1 || rows[0].Status != model.BackupRecordStatusFailed || rows[0].CompletedAt == nil {
		t.Fatalf("summary failure left an active run: %+v err=%v", rows, err)
	}
	s.tasks = tasks
	next, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || next == nil || next.ID == rows[0].ID || next.Status != model.BackupRecordStatusSuccess {
		t.Fatalf("cannot retry after failure: %+v err=%v", next, err)
	}
	_, err = s.DownloadRecord(canceled, next.ID)
	requireExecutionQueueError(t, err, "BACKUP_RECORD_GET_FAILED")
	err = s.DeleteRecord(canceled, next.ID)
	requireExecutionQueueError(t, err, "BACKUP_RECORD_GET_FAILED")
	if err := s.DeleteRecord(ctx, next.ID); err != nil {
		t.Fatalf("a canceled operation retained the record lock: %v", err)
	}
	_, err = s.getRecordDetail(ctx, next.ID)
	requireExecutionQueueError(t, err, "BACKUP_RECORD_NOT_FOUND")
	requireExecutionQueueError(t, s.DeleteRecord(ctx, next.ID), "BACKUP_RECORD_NOT_FOUND")
}

type executionBaselineLookup struct {
	repository.BackupRecordRepository
	record *model.BackupRecord
	err    error
}

func (r executionBaselineLookup) LatestFull(context.Context, uint, uint) (*model.BackupRecord, error) {
	return r.record, r.err
}

func TestBackupExecutionUnusableDifferentialBaseFallsBackToFull(t *testing.T) {
	s, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	ctx := t.Context()
	task, err := tasks.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("load task: %v", err)
	}
	task.BackupMode = model.BackupModeDifferential
	task.DiffFullIntervalDays = 0
	source, err := captureBackupSource(task)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := backup.EncodeManifest(backup.Manifest{})
	if err != nil {
		t.Fatal(err)
	}
	valid, err := backup.EncodeManifest(backup.Manifest{Entries: []backup.ManifestEntry{{Path: "index.html", Size: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		ageDays  int
		manifest string
		readErr  error
		usable   bool
	}{
		{"recent", 1, string(valid), nil, true},
		{"expired", 8, string(valid), nil, false},
		{"malformed", 1, "incomplete manifest", nil, false},
		{"empty", 1, string(empty), nil, false},
		{"unavailable", 1, string(valid), errors.New("baseline lookup failed"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &model.BackupRecord{ID: 7, TaskID: task.ID, SourceSnapshot: source, Manifest: tc.manifest, StoragePath: "snapshot.tar", StartedAt: time.Now().UTC().AddDate(0, 0, -tc.ageDays)}
			s.records = executionBaselineLookup{records, row, tc.readErr}
			id, manifest, ok := s.resolveDifferentialBase(ctx, task, backup.NewExecutionLogger(8, nil))
			if ok != tc.usable || ok && (id != row.ID || len(manifest.Entries) != 1) || !ok && (id != 0 || len(manifest.Entries) != 0) {
				t.Fatalf("base=%d entries=%d usable=%t", id, len(manifest.Entries), ok)
			}
		})
	}
}

func requireExecutionQueueError(t *testing.T, err error, code string) {
	t.Helper()
	var app *apperror.AppError
	if !errors.As(err, &app) || app.Code != code {
		t.Fatalf("expected %s, got %v", code, err)
	}
}

type executionNodeLookup struct {
	repository.NodeRepository
	node *model.Node
}

func (r executionNodeLookup) FindByID(_ context.Context, id uint) (*model.Node, error) {
	if id != r.node.ID {
		return nil, nil
	}
	copy := *r.node
	return &copy, nil
}

type executionDispatchProbe func(uint, string, any) (uint, error)

func (f executionDispatchProbe) EnqueueCommand(_ context.Context, id uint, kind string, payload any) (uint, error) {
	return f(id, kind, payload)
}

func TestBackupExecutionRemoteDispatchRecovery(t *testing.T) {
	ctx := t.Context()
	node := &model.Node{Name: "edge", Token: "edge-test", Status: model.NodeStatusOffline, LastSeen: time.Now().UTC()}
	s, _, tasks, _, records, _, _ := newExecutionTestServices(t, node)
	task, err := tasks.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("load task: %v", err)
	}
	task.NodeID = node.ID
	task.MaintenanceWindows = "time=22:00-06:00"
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2025, 1, 6, 12, 0, 0, 0, time.UTC) }
	s.SetClusterDependencies(executionNodeLookup{node: node}, nil)
	_, err = s.RunTaskByID(ctx, task.ID)
	requireExecutionQueueError(t, err, "BACKUP_TASK_OUTSIDE_WINDOW")
	task.MaintenanceWindows = ""
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	_, err = s.RunTaskByID(ctx, task.ID)
	requireExecutionQueueError(t, err, "BACKUP_DISPATCH_UNAVAILABLE")

	var dispatched []uint
	unavailable := errors.New("queue unavailable")
	s.SetClusterDependencies(executionNodeLookup{node: node}, executionDispatchProbe(func(id uint, kind string, payload any) (uint, error) {
		data, ok := payload.(map[string]any)
		if id != node.ID || kind != model.AgentCommandTypeRunTask || !ok || data["taskId"] != task.ID {
			t.Fatalf("unexpected dispatch: node=%d kind=%q payload=%v", id, kind, payload)
		}
		recordID, ok := data["recordId"].(uint)
		if !ok || recordID == 0 {
			t.Fatalf("missing record ID in %v", data)
		}
		dispatched = append(dispatched, recordID)
		if len(dispatched) == 1 {
			return 0, unavailable
		}
		return 42, nil
	}))
	task.BackupMode = model.BackupModeRepository
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	_, err = s.RunTaskByID(ctx, task.ID)
	requireExecutionQueueError(t, err, "BACKUP_TASK_REPOSITORY_REMOTE_UNSUPPORTED")
	if rows, err := records.ListByTask(ctx, task.ID); err != nil || len(rows) != 0 {
		t.Fatalf("preflight rejection created records: %d, %v", len(rows), err)
	}
	task.BackupMode = model.BackupKindFull
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"NODE_OFFLINE", "AGENT_COMMAND_ENQUEUE_FAILED"} {
		_, err = s.RunTaskByID(ctx, task.ID)
		requireExecutionQueueError(t, err, code)
		if code == "NODE_OFFLINE" && len(dispatched) != 0 {
			t.Fatal("sent command to offline node")
		}
		if code == "AGENT_COMMAND_ENQUEUE_FAILED" && !errors.Is(err, unavailable) {
			t.Fatalf("lost enqueue error: %v", err)
		}
		current, err := tasks.FindByID(ctx, task.ID)
		if err != nil || current == nil || current.LastStatus != model.BackupRecordStatusFailed {
			t.Fatalf("failed dispatch left the task blocked: %v", err)
		}
		node.Status = model.NodeStatusOnline
	}
	detail, err := s.RunTaskByID(ctx, task.ID)
	if err != nil || detail == nil || detail.Status != model.BackupRecordStatusRunning || detail.NodeID != node.ID || len(dispatched) != 2 || detail.ID != dispatched[1] {
		t.Fatalf("retry=%+v dispatched=%v err=%v", detail, dispatched, err)
	}
	rows, err := records.ListByTask(ctx, task.ID)
	if err != nil || len(rows) != 3 {
		t.Fatalf("records=%d err=%v", len(rows), err)
	}
	for _, row := range rows {
		if row.ID == detail.ID {
			continue
		}
		if row.Status != model.BackupRecordStatusFailed || row.CompletedAt == nil || row.ErrorMessage == "" || row.StorageTargetID != 1 {
			t.Fatalf("incomplete failed attempt: %+v", row)
		}
	}
}

func TestBackupExecutionCancelQueuedWork(t *testing.T) {
	for _, scope := range []string{"node", "global"} {
		t.Run(scope, func(t *testing.T) {
			ctx := t.Context()
			node := &model.Node{Name: "local", Token: "local-test", IsLocal: true, Status: model.NodeStatusOnline, MaxConcurrent: 1, BandwidthLimit: "3M"}
			s, _, tasks, _, records, _, _ := newExecutionTestServices(t, node)
			s.SetClusterDependencies(executionNodeLookup{node: node}, nil)
			s.bandwidthLimit = "1M"
			slots := s.semaphore
			if scope == "node" {
				task, err := tasks.FindByID(ctx, 1)
				if err != nil || task == nil {
					t.Fatalf("load task: %v", err)
				}
				task.NodeID = node.ID
				if err := tasks.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
				slots = s.acquireNodeSemaphore(ctx, node.ID)
				if cap(slots) != 1 || s.acquireNodeSemaphore(ctx, node.ID) != slots || s.effectiveBandwidth(ctx, node.ID) != "3M" {
					t.Fatal("node limit was not shared across runs")
				}
				node.BandwidthLimit = ""
				if s.effectiveBandwidth(ctx, node.ID) != "1M" || s.effectiveBandwidth(ctx, 999) != "1M" || s.acquireNodeSemaphore(ctx, 999) != nil {
					t.Fatal("missing limits should use global settings")
				}
			}
			for range cap(slots) {
				slots <- struct{}{}
			}
			var queued func(context.Context)
			s.async = func(job func(context.Context)) bool { queued = job; return true }
			first, err := s.RunTaskByID(ctx, 1)
			if err != nil || first == nil || queued == nil || first.Status != model.BackupRecordStatusRunning {
				t.Fatalf("queue first run: %+v, %v", first, err)
			}
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			queued(canceled)
			row, err := records.FindByID(ctx, first.ID)
			if err != nil || row == nil || row.Status != model.BackupRecordStatusFailed || row.CompletedAt == nil || row.ErrorMessage != context.Canceled.Error() || row.StoragePath != "" {
				t.Fatalf("queued cancellation was not finalized: %+v err=%v", row, err)
			}
			if len(slots) != cap(slots) {
				t.Fatal("canceled run released a slot owned by another job")
			}
			for range cap(slots) {
				<-slots
			}
			s.async = func(func(context.Context)) bool { return false }
			_, err = s.RunTaskByID(ctx, 1)
			requireExecutionQueueError(t, err, "BACKUP_SERVICE_SHUTTING_DOWN")
			rows, err := records.ListByTask(ctx, 1)
			if err != nil || len(rows) != 2 {
				t.Fatalf("rows=%d err=%v", len(rows), err)
			}
			for _, attempt := range rows {
				if attempt.Status != model.BackupRecordStatusFailed || attempt.CompletedAt == nil {
					t.Fatalf("shutdown stranded record %d", attempt.ID)
				}
			}
		})
	}
}

type retryTargetSequence struct {
	repository.StorageTargetRepository
	read int
}

func (r *retryTargetSequence) FindByID(_ context.Context, id uint) (*model.StorageTarget, error) {
	r.read++
	return &model.StorageTarget{ID: id, Enabled: true, Type: "local_disk", QuotaBytes: int64(r.read)}, nil
}

func TestBackupExecutionRechecksUploadAfterBackoff(t *testing.T) {
	repo := &retryTargetSequence{}
	s := &BackupExecutionService{targets: repo}
	target := &model.StorageTarget{ID: 1, Type: "local_disk", Enabled: true, QuotaBytes: 1}
	err := s.waitForUploadRetry(t.Context(), target, time.Millisecond)
	requireExecutionQueueError(t, err, "BACKUP_STORAGE_TARGET_CHANGED")
	if repo.read != 2 {
		t.Fatalf("expected checks before and after delay, got %d", repo.read)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	repo.read = 0
	if err := s.waitForUploadRetry(ctx, target, time.Second); !errors.Is(err, context.Canceled) || repo.read != 1 {
		t.Fatalf("canceled backoff: reads=%d err=%v", repo.read, err)
	}
}

type executionReplicationProbe func(uint, uint)

func (p executionReplicationProbe) TriggerAutoReplication(_ context.Context, task *model.BackupTask, record *model.BackupRecord) {
	p(task.ID, record.ID)
}

func TestBackupExecutionAfterSuccessIsolatesDependencyFailures(t *testing.T) {
	ctx := t.Context()
	s, _, _, _, records, _, _ := newExecutionTestServices(t)
	upstream := &model.BackupTask{ID: 77, ReplicationTargetIDs: "2"}
	record := &model.BackupRecord{ID: 42, TaskID: 77, Status: model.BackupRecordStatusFailed}
	var replications, resolutions int
	s.SetReplicationTrigger(executionReplicationProbe(func(taskID, recordID uint) {
		if taskID != 77 || recordID != 42 {
			t.Fatalf("replication for %d/%d", taskID, recordID)
		}
		replications++
	}))
	s.SetDependentsResolver(dependentProbe(func(_ context.Context, id uint) ([]uint, error) {
		if id != 77 {
			t.Fatalf("unexpected upstream id %d", id)
		}
		resolutions++
		if resolutions == 1 {
			return nil, errors.New("dependency lookup unavailable")
		}
		return []uint{999, 1}, nil
	}))
	var jobs []func(context.Context)
	s.async = func(job func(context.Context)) bool { jobs = append(jobs, job); return true }
	s.AfterBackupSuccess(ctx, upstream, record)
	if len(jobs) != 0 || replications != 0 {
		t.Fatal("failed backup triggered downstream work")
	}
	record.Status = model.BackupRecordStatusSuccess
	s.AfterBackupSuccess(ctx, upstream, record)
	if len(jobs) != 1 || replications != 1 {
		t.Fatal("expected replication and one resolver")
	}
	jobs[0](ctx)
	if resolutions != 1 || len(jobs) != 1 {
		t.Fatal("resolver failure scheduled work")
	}
	record.BackupKind = model.BackupKindRepository
	s.AfterBackupSuccess(ctx, upstream, record)
	if replications != 1 || len(jobs) != 2 {
		t.Fatal("repository backup should only resolve dependencies")
	}
	jobs[1](ctx)
	rows, err := records.ListByTask(ctx, 1)
	if err != nil || len(rows) != 1 || rows[0].Status != model.BackupRecordStatusRunning || len(jobs) != 3 {
		t.Fatalf("missing first dependency prevented second dispatch: %v err=%v", rows, err)
	}
	s.SetDependentsResolver(nil)
	jobs[2](ctx)
	saved, err := records.FindByID(ctx, rows[0].ID)
	if err != nil || saved == nil || saved.Status != model.BackupRecordStatusSuccess || strings.TrimSpace(saved.StoragePath) == "" {
		t.Fatalf("dependent backup did not complete: %+v err=%v", saved, err)
	}
}
