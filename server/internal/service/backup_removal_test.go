package service

import (
	"context"
	"testing"
)

func TestTaskRemovalExcludesStartEditAndNewDependents(t *testing.T) {
	ctx := context.Background()
	s, _, tasks, targets, _, _, _ := newExecutionTestServices(t)
	svc := NewBackupTaskService(tasks, targets, s.cipher)
	release := tasks.TryRemove(1)
	if release == nil {
		t.Fatal("task already in use")
	}
	defer release()
	if _, err := s.RunTaskByIDSync(ctx, 1); err == nil {
		t.Fatal("started a task during deletion")
	}
	if _, err := svc.Toggle(ctx, 1, false); err == nil {
		t.Fatal("paused a task during deletion")
	}
	draft := BackupTaskUpsertInput{Name: "dependent", Type: "file", SourcePath: "/data", StorageTargetID: 1}
	if _, err := svc.Update(ctx, 1, draft); err == nil {
		t.Fatal("edited a task during deletion")
	}
	draft.DependsOnTaskIDs = []uint{1}
	if _, err := svc.Create(ctx, draft); err == nil {
		t.Fatal("created dependent during deletion")
	}
	if _, err := svc.Delete(ctx, 1); err == nil {
		t.Fatal("deleted a task twice")
	}
	release()
	if _, err := svc.Toggle(ctx, 1, false); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteRecordRemovesEverySuccessfulLocalCopy(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	backup, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || backup.Status != "success" {
		t.Fatalf("backup: %+v, %v", backup, err)
	}
	assertBackupCopies(t, paths, backup, true)
	if err := s.DeleteRecord(ctx, backup.ID); err != nil {
		t.Fatal(err)
	}
	assertBackupCopies(t, paths, backup, false)
	if record, err := s.records.FindByID(ctx, backup.ID); err != nil || record != nil {
		t.Fatalf("unexpected record after delete: %+v, %v", record, err)
	}
}

func TestDeleteRecordPreparesAllCopiesBeforeRemovingAny(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	backup, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || backup.Status != "success" {
		t.Fatalf("backup: %+v, %v", backup, err)
	}
	primary, err := s.targets.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	primary.ConfigCiphertext = "unreadable"
	if err := s.targets.Update(ctx, primary); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRecord(ctx, backup.ID); err == nil {
		t.Fatal("deleted a partially accessible record")
	}
	assertBackupCopies(t, paths, backup, true)
}
