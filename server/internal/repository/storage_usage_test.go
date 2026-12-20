package repository

import (
	"backupx/server/internal/model"
	"testing"
)

func TestStorageUsageCountsEachDestinationOnce(t *testing.T) {
	repo := newBackupRecordTestRepository(t)
	ctx := t.Context()
	add := func(item any) {
		t.Helper()
		if err := repo.db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	add(&model.BackupRecord{StorageTargetID: 1, TaskID: 1, Status: "success", FileSize: 400, StorageUploadResults: `[
 {"storageTargetId":1,"status":"success"},
 {"storageTargetId":2,"status":"success"},
 {"storageTargetId":2,"status":"success"},
 {"storageTargetId":3,"status":"failed"},
 null, "bad"
 ]`})
	add(&model.BackupRecord{StorageTargetID: 2, TaskID: 1, Status: "success", FileSize: 60, StorageUploadResults: "bad"})
	add(&model.BackupRecord{StorageTargetID: 2, TaskID: 1, Status: "failed", FileSize: 900})
	add(&model.BackupRecord{StorageTargetID: 1, TaskID: 1, Status: "running", FileSize: 1000})
	add(&model.BackupRecord{StorageTargetID: 1, TaskID: 1, Status: "success", FileSize: 300, BackupKind: "repository", StorageUploadResults: `[{"storageTargetId":1,"status":"success","fileSize":10},{"storageTargetId":3,"status":"success","fileSize":40}]`})
	for _, op := range []struct {
		source, target uint
		status         string
	}{
		{1, 3, "success"}, {1, 3, "success"}, {1, 2, "success"}, {2, 1, "success"}, {2, 3, "failed"}, {999, 2, "success"},
	} {
		add(&model.ReplicationRecord{BackupRecordID: op.source, DestTargetID: op.target, TaskID: 1, Status: op.status})
	}
	want := []BackupStorageUsageItem{
		{StorageTargetID: 1, StorageAmounts: StorageAmounts{RecordCount: 3, ReplicaCount: 1, PrimaryBytes: 700, ReplicaBytes: 60, TotalSize: 760}},
		{StorageTargetID: 2, StorageAmounts: StorageAmounts{RecordCount: 2, AdditionalCount: 1, PrimaryBytes: 60, AdditionalBytes: 400, TotalSize: 460}},
		{StorageTargetID: 3, StorageAmounts: StorageAmounts{AdditionalCount: 1, ReplicaCount: 1, AdditionalBytes: 300, ReplicaBytes: 400, TotalSize: 700}},
	}
	rows, err := repo.StorageUsage(ctx)
	if err != nil || len(rows) != len(want) {
		t.Fatalf("usage: %+v %v", rows, err)
	}
	for i, row := range rows {
		if row != want[i] {
			t.Fatalf("row %d got %+v want %+v", i, row, want[i])
		}
		one, err := repo.TargetStorageUsage(ctx, row.StorageTargetID, 0)
		if err != nil || one != row {
			t.Fatalf("target %d: %+v %v", row.StorageTargetID, one, err)
		}
	}
	one, err := repo.TargetStorageUsage(ctx, 3, 1)
	if err != nil || one.TotalSize != 300 || one.ReplicaBytes != 0 {
		t.Fatalf("replacement: %+v %v", one, err)
	}
	empty, err := repo.TargetStorageUsage(ctx, 4, 0)
	if err != nil || empty != (BackupStorageUsageItem{StorageTargetID: 4}) {
		t.Fatalf("empty: %+v %v", empty, err)
	}
}
