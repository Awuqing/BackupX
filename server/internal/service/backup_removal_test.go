package service

import (
	"context"
	"strings"
	"testing"

	"backupx/server/internal/model"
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

func TestDeletePreservesEveryCopyAndTaskWhenAnotherRecordUsesTheSameObject(t *testing.T) {
	ctx := t.Context()
	s, paths := newDualTargetTask(t)
	task, err := s.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.MaxBackups = 5
	if err := s.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("first: %+v %v", first, err)
	}
	another, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || another.Status != "success" {
		t.Fatalf("second: %+v %v", another, err)
	}
	// 另一任务的锁定记录与第一条备份共用辅助目标，第二份备份本身可删除。
	other := &model.BackupRecord{TaskID: 42, StorageTargetID: 2, StoragePath: first.StoragePath, Locked: true, Status: "success"}
	if err := s.records.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	svc := NewBackupRecordService(s.records, s, nil)
	page, err := svc.ArchiveConflicts(ctx, 1, 3, 1)
	if err != nil || page.Total != 1 || page.Page != 1 || page.Items[0].OtherID != other.ID || page.Items[0].RecordID != first.ID {
		t.Fatalf("task scope: %+v, %v", page, err)
	}
	all, err := svc.ArchiveConflicts(ctx, 0, 2, 1)
	if err != nil || all.Total != 2 || len(all.Items) != 1 || all.Items[0].RecordID != other.ID {
		t.Fatalf("all scopes: %+v, %v", all, err)
	}
	if err := s.DeleteRecord(ctx, first.ID); err == nil || !strings.Contains(err.Error(), "还有其他记录") {
		t.Fatalf("single: %v", err)
	}
	tasks := NewBackupTaskService(s.tasks, s.targets, s.cipher)
	tasks.SetExecutionService(s)
	preview, err := tasks.PreviewRemoval(ctx, []uint{1})
	if err != nil || len(preview) != 1 || preview[0].SharedCount != 1 || preview[0].RecordCount != 2 {
		t.Fatalf("removal preview: %+v %v", preview, err)
	}
	if _, err := tasks.Delete(ctx, 1); err == nil || !strings.Contains(err.Error(), "还有其他记录") {
		t.Fatalf("task: %v", err)
	}
	for _, item := range []*BackupRecordDetail{first, another} {
		assertBackupCopies(t, paths, item, true)
		if old, err := s.records.FindByID(ctx, item.ID); err != nil || old == nil {
			t.Fatalf("missing #%d: %v", item.ID, err)
		}
	}
}
