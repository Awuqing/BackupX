package service

import (
	"context"
	"testing"
)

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
