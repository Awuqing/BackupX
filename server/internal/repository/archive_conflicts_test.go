package repository

import (
	"reflect"
	"testing"

	"backupx/server/internal/model"
)

func TestArchiveConflictsTrackEachStorageObjectAcrossTasks(t *testing.T) {
	r := newBackupRecordTestRepository(t)
	records := []model.BackupRecord{
		{TaskID: 1, StorageTargetID: 1, StoragePath: "same", Status: "success", Locked: true},
		{TaskID: 2, StorageTargetID: 2, StoragePath: "same", Status: "success", StorageUploadResults: `[{"storageTargetId":2,"status":"success"},{"storageTargetId":1,"status":" Success "},{"storageTargetId":4,"status":"failed"}]`},
		{TaskID: 1, StorageTargetID: 4, StoragePath: "same", Status: "success", StorageUploadResults: `[{"storageTargetId":4,"status":"success"},{"storageTargetId":4,"status":"success"}]`},
		{TaskID: 1, StorageTargetID: 3, StoragePath: "other", Status: "success", StorageUploadResults: `[null,"bad",{"storageTargetId":5,"storagePath":" custom ","status":"success"}]`},
		{TaskID: 1, StorageTargetID: 5, StoragePath: "custom", Status: "success", StorageUploadResults: "invalid"},
		{TaskID: 1, StorageTargetID: 1, StoragePath: "same", Status: "failed", StorageUploadResults: `[{"storageTargetId":1,"status":"failed"}]`},
		{TaskID: 1, StorageTargetID: 1, StoragePath: "", Status: "failed"},
		{TaskID: 1, StorageTargetID: 1, StoragePath: "", Status: "failed"},
	}
	if err := r.db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}
	got, err := r.SharedArchiveTargets(t.Context())
	if err != nil || !reflect.DeepEqual(got, map[uint]uint{1: 1, 2: 1, 4: 5, 5: 5}) {
		t.Fatalf("shared: %v, %v", got, err)
	}
	rows, err := r.ArchiveConflicts(t.Context())
	if err != nil || len(rows) != 4 || rows[0].RecordID != 1 || rows[0].OtherID != 2 || rows[0].Replica {
		t.Fatalf("owners: %+v, %v", rows, err)
	}
}

func TestArchiveConflictsIncludeIndependentAndDetachedCopies(t *testing.T) {
	r := newBackupRecordTestRepository(t)
	ctx := t.Context()
	row := model.BackupRecord{TaskID: 1, StorageTargetID: 1, StoragePath: "archive", Status: "success"}
	if err := r.Create(ctx, &row); err != nil {
		t.Fatal(err)
	}
	for _, rep := range []model.ReplicationRecord{
		{BackupRecordID: 91, DestTargetID: 1, StoragePath: "archive", Status: "success"},
		{BackupRecordID: 1, DestTargetID: 2, StoragePath: "archive", Status: "success"},
		{BackupRecordID: 1, DestTargetID: 2, StoragePath: "archive", Status: "success"},
		{BackupRecordID: 22, DestTargetID: 2, StoragePath: "archive", Status: "failed"},
		{BackupRecordID: 75, DestTargetID: 3, StoragePath: "archive", Status: "running"},
	} {
		if err := r.db.Create(&rep).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, err := r.ArchiveConflicts(ctx)
	if err != nil || len(rows) != 2 || rows[0].RecordID != 1 || rows[1].RecordID != 91 || !rows[1].Replica {
		t.Fatalf("copies: %+v, %v", rows, err)
	}
	targets, err := r.SharedArchiveTargets(ctx)
	if err != nil || !reflect.DeepEqual(targets, map[uint]uint{1: 1}) {
		t.Fatalf("wrong removal guard: %+v, %v", targets, err)
	}
	for _, tc := range []struct {
		record, target uint
		path           string
		want           bool
	}{
		{1, 1, "archive", true}, {1, 2, "archive", false}, {2, 2, "archive", true}, {1, 3, "archive", true}, {1, 3, "other", false}, {1, 4, "archive", false},
	} {
		got, err := r.ReplicationDestinationTaken(ctx, tc.record, tc.target, tc.path)
		if err != nil || got != tc.want {
			t.Fatalf("destination %+v: %v, %v", tc, got, err)
		}
	}
}
