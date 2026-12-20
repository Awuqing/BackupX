package service

import (
	"context"
	"testing"

	"backupx/server/internal/model"
)

func TestTaskRemovalPreviewProtectsNewHistoryAndOrdersDependencies(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	tasks := NewBackupTaskService(s.tasks, s.targets, s.cipher)
	tasks.SetExecutionService(s)
	before, err := tasks.PreviewRemoval(ctx, []uint{1})
	if err != nil || len(before) != 1 || before[0].RecordCount != 0 {
		t.Fatalf("preview: %+v, %v", before, err)
	}
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("backup: %+v, %v", first, err)
	}
	if _, err := tasks.DeleteIfUnchanged(ctx, 1, &before[0].Revision); err == nil {
		t.Fatal("accepted stale preview")
	}
	assertBackupCopies(t, paths, first, true)
	child, err := tasks.Create(ctx, BackupTaskUpsertInput{Name: "downstream", Type: "file", SourcePath: "/data", StorageTargetID: 1, DependsOnTaskIDs: []uint{1}})
	if err != nil {
		t.Fatal(err)
	}
	one, err := tasks.PreviewRemoval(ctx, []uint{1})
	if err != nil || len(one) != 1 || len(one[0].BlockedBy) != 1 || one[0].RecordCount != 1 || one[0].TotalSize != first.FileSize {
		t.Fatalf("blocked preview: %+v, %v", one, err)
	}
	both, err := tasks.PreviewRemoval(ctx, []uint{1, child.ID})
	if err != nil || len(both) != 2 || both[0].ID != child.ID || both[1].ID != 1 || len(both[1].BlockedBy) != 0 {
		t.Fatalf("ordered preview: %+v, %v", both, err)
	}
	assertBackupCopies(t, paths, first, true)
	ids := []uint{both[0].ID, both[1].ID}
	revisions := map[uint]string{ids[0]: both[0].Revision, ids[1]: both[1].Revision}
	results := tasks.BatchDeleteIfUnchanged(ctx, ids, revisions)
	if len(results) != 2 || !results[0].Success || !results[1].Success {
		t.Fatalf("delete after preview: %+v", results)
	}
	assertBackupCopies(t, paths, first, false)
}

func TestDeleteTaskPreflightsLocksAndDownloadsAcrossAllRecords(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	tasks := NewBackupTaskService(s.tasks, s.targets, s.cipher)
	tasks.SetExecutionService(s)
	scheduler := &backupTaskSchedulerStub{}
	tasks.SetScheduler(scheduler)
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("first backup: %+v, %v", first, err)
	}
	if changed, err := s.records.SetLocked(ctx, first.ID, true); err != nil || !changed {
		t.Fatalf("lock: %v %v", changed, err)
	}
	second, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || second.Status != "success" {
		t.Fatalf("second backup: %+v, %v", second, err)
	}
	assertBlocked := func() {
		t.Helper()
		if _, err := tasks.Delete(ctx, 1); err == nil {
			t.Fatal("deleted a protected task")
		}
		if len(scheduler.removedIDs) != 0 {
			t.Fatal("unscheduled task before completing checks")
		}
		assertBackupCopies(t, paths, first, true)
		assertBackupCopies(t, paths, second, true)
	}
	assertBlocked()
	if changed, err := s.records.SetLocked(ctx, first.ID, false); err != nil || !changed {
		t.Fatalf("unlock: %v %v", changed, err)
	}
	download, err := s.DownloadRecord(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertBlocked()
	if err := download.Reader.Close(); err != nil {
		t.Fatal(err)
	}
	clients := trackLocalProviders(s.storageRegistry)
	stale := "expired"
	if _, err := tasks.DeleteIfUnchanged(ctx, 1, &stale); err == nil {
		t.Fatal("stale preview must not delete anything")
	}
	clients.checkReleased(t, 2)
	result, err := tasks.Delete(ctx, 1)
	clients.checkReleased(t, 4)
	if err != nil || result.RecordCount != 2 || result.CleanedFiles != 4 || result.QueuedFiles != 0 {
		t.Fatalf("delete after release: %+v, %v", result, err)
	}
	assertBackupCopies(t, paths, first, false)
	assertBackupCopies(t, paths, second, false)
	if records, err := s.records.ListByTask(ctx, 1); err != nil || len(records) != 0 {
		t.Fatalf("left orphaned records: %d, %v", len(records), err)
	}
	if task, err := s.tasks.FindByID(ctx, 1); err != nil || task != nil {
		t.Fatalf("task remained after cleanup: %+v, %v", task, err)
	}
}

func TestDeleteTaskPreservesRunningBackupsAndPausedDependents(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	tasks := NewBackupTaskService(s.tasks, s.targets, s.cipher)
	tasks.SetExecutionService(s)
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("backup: %+v, %v", first, err)
	}
	child, err := tasks.Create(ctx, BackupTaskUpsertInput{Name: "paused", Type: "file", SourcePath: "/data", StorageTargetID: 1, DependsOnTaskIDs: []uint{1}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tasks.Delete(ctx, 1); err == nil {
		t.Fatal("deleted an upstream task")
	}
	if _, err := tasks.Delete(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.records.Create(ctx, &model.BackupRecord{TaskID: 1, Status: "running", StorageTargetID: 1, StartedAt: s.now()}); err != nil {
		t.Fatal(err)
	}
	if result := tasks.BatchDeleteTasks(ctx, []uint{1}); len(result) != 1 || result[0].Success {
		t.Fatalf("unexpected batch result: %+v", result)
	}
	assertBackupCopies(t, paths, first, true)
}
