package repository

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestOperationResultsCannotOverwriteSourcesOrReviveRecords(t *testing.T) {
	restores, backupID := newRestoreRecordTestRepository(t)
	ctx := t.Context()
	verifies := NewVerificationRecordRepository(restores.db)
	copies := NewReplicationRecordRepository(restores.db)
	start := time.Now().UTC()
	end := start.Add(45 * time.Second)
	verify := &model.VerificationRecord{TaskID: 1, BackupRecordID: backupID, StartedAt: start, Status: "running", Mode: "deep"}
	if err := verifies.Create(ctx, verify); err != nil {
		t.Fatal(err)
	}
	if err := verifies.Update(ctx, &model.VerificationRecord{Status: "failed"}); err == nil {
		t.Fatal("accepted update with no record ID")
	}
	verify.Status, verify.CompletedAt, verify.Summary, verify.LogContent = "success", &end, "checked", "done"
	verify.BackupRecordID, verify.TaskID, verify.Mode = 999, 999, "quick"
	if err := verifies.Update(ctx, verify); err != nil {
		t.Fatal(err)
	}
	verify.Status = "failed"
	if err := verifies.Update(ctx, verify); err == nil {
		t.Fatal("overwrote terminal verification")
	}
	saved, err := verifies.FindByID(ctx, verify.ID)
	if err != nil || saved == nil || saved.BackupRecordID != backupID || saved.TaskID != 1 || saved.Mode != "deep" || saved.Status != "success" || saved.Summary != "checked" || saved.LogContent != "done" {
		t.Fatalf("unexpected verification: %+v %v", saved, err)
	}
	if err := verifies.Delete(ctx, verify.ID); err != nil {
		t.Fatal(err)
	}
	if err := verifies.Update(ctx, verify); err == nil {
		t.Fatal("recreated deleted verification")
	}
	copy := &model.ReplicationRecord{TaskID: 1, BackupRecordID: backupID, SourceTargetID: 1, DestTargetID: 1, StartedAt: start, Status: "running", StoragePath: "original"}
	if err := copies.Create(ctx, copy); err != nil {
		t.Fatal(err)
	}
	copy.DestTargetID, copy.StoragePath = 999, "changed"
	copy.Status, copy.CompletedAt, copy.Checksum, copy.FileSize = "success", &end, "result", 42
	if err := copies.Update(ctx, copy); err != nil {
		t.Fatal(err)
	}
	mirror, err := copies.FindByID(ctx, copy.ID)
	if err != nil || mirror == nil || mirror.Status != "success" || mirror.Checksum != "result" || mirror.FileSize != 42 || mirror.DestTargetID != 1 || mirror.StoragePath != "original" {
		t.Fatalf("unexpected replica: %+v %v", mirror, err)
	}
}

func TestOperationListsOnlyLoadSummaryFields(t *testing.T) {
	restores, backupID := newRestoreRecordTestRepository(t)
	ctx := context.Background()
	verifies := NewVerificationRecordRepository(restores.db)
	copies := NewReplicationRecordRepository(restores.db)
	now := time.Now().UTC()
	if err := restores.db.Model(&model.BackupRecord{}).Where("id = ?", backupID).Updates(map[string]any{"manifest": "large", "log_content": "backup logs"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := restores.Create(ctx, &model.RestoreRecord{TaskID: 1, BackupRecordID: backupID, StartedAt: now, Status: "failed", LogContent: "restore log"}); err != nil {
			t.Fatal(err)
		}
		if err := verifies.Create(ctx, &model.VerificationRecord{TaskID: 1, BackupRecordID: backupID, StartedAt: now, Status: "success", Mode: "quick", LogContent: "verify log"}); err != nil {
			t.Fatal(err)
		}
		if err := copies.Create(ctx, &model.ReplicationRecord{TaskID: 1, BackupRecordID: backupID, SourceTargetID: 1, DestTargetID: 1, StartedAt: now, Status: "running"}); err != nil {
			t.Fatal(err)
		}
	}
	restoreList, err := restores.List(ctx, RestoreRecordListOptions{Limit: 1})
	if err != nil || len(restoreList) != 1 {
		t.Fatalf("restore list: %d %v", len(restoreList), err)
	}
	restore := restoreList[0]
	if restore.ID != 2 || restore.LogContent != "" || restore.Task.Name != "website" || restore.Task.SourcePath != "" || restore.BackupRecord.FileName != "website.tar.gz" || restore.BackupRecord.Manifest != "" {
		t.Fatal("restore list should include only display fields in stable order")
	}
	detail, err := restores.FindByID(ctx, restore.ID)
	if err != nil || detail == nil || detail.LogContent != "restore log" {
		t.Fatalf("missing detail log: %v", err)
	}
	verifyList, err := verifies.List(ctx, VerificationRecordListOptions{Limit: 1})
	if err != nil || len(verifyList) != 1 {
		t.Fatalf("verify list: %d %v", len(verifyList), err)
	}
	verify := verifyList[0]
	if verify.ID != 2 || verify.LogContent != "" || verify.Task.Name != "website" || verify.BackupRecord.FileName != "website.tar.gz" || verify.BackupRecord.LogContent != "" {
		t.Fatal("verification should not preload logs or the complete source record")
	}
	copyList, err := copies.List(ctx, ReplicationRecordListOptions{Limit: 1})
	if err != nil || len(copyList) != 1 {
		t.Fatalf("copy list: %d %v", len(copyList), err)
	}
	record := copyList[0]
	if record.ID != 2 || record.SourceTarget.Name != "local" || record.DestTarget.Name != "local" || record.DestTarget.ConfigCiphertext != "" || record.BackupRecord.Manifest != "" {
		t.Fatal("replication should not preload credentials or source manifests")
	}
	other := uint(4)
	counts, err := restores.CountByStatus(ctx, RestoreRecordListOptions{BackupRecordID: &backupID, DateFrom: &now, DateTo: &now, Limit: 1, Offset: 1})
	if err != nil || counts["failed"] != 2 {
		t.Fatalf("inclusive restore counts: %v, %v", counts, err)
	}
	counts, err = restores.CountByStatus(ctx, RestoreRecordListOptions{NodeID: &other})
	if err != nil || len(counts) != 0 {
		t.Fatalf("node filter: %v, %v", counts, err)
	}
	counts, err = verifies.CountByStatus(ctx, VerificationRecordListOptions{TaskID: &other})
	if err != nil || len(counts) != 0 {
		t.Fatalf("task filter: %v, %v", counts, err)
	}
	counts, err = copies.CountByStatus(ctx, ReplicationRecordListOptions{DestTargetID: &other})
	if err != nil || len(counts) != 0 {
		t.Fatalf("destination filter: %v, %v", counts, err)
	}
}
