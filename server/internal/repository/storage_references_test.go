package repository

import (
	"backupx/server/internal/model"
	"testing"
)

func TestStorageReferencesIncludeHistoricalWritesAndActiveOperations(t *testing.T) {
	s := newStorageTestRepository(t)
	ctx := t.Context()
	item := &model.StorageTarget{Name: "archive", Enabled: true, ConfigCiphertext: "protected", Type: "local_disk"}
	if err := s.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	if item.ID != 1 {
		t.Fatal("test fixture requires target 1")
	}
	if result, err := s.References(ctx, 77); err != nil || result != nil {
		t.Fatal("missing target has references")
	}
	insert := func(v any) {
		t.Helper()
		if err := s.db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	insert(&model.BackupTask{Name: "multi", StorageTargetID: 2, ReplicationTargetIDs: "11,21"})
	insert(&model.BackupTaskStorageTarget{BackupTaskID: 1, StorageTargetID: 1})
	insert(&model.BackupTask{Name: "other", StorageTargetID: 2, ReplicationTargetIDs: "11, 1"})
	insert(&model.BackupTask{Name: "legacy", StorageTargetID: 1})
	insert(&model.BackupTask{Name: "unrelated", StorageTargetID: 2, ReplicationTargetIDs: "11,21"})
	const both = `[{"storageTargetId":1,"status":"success"},{"storageTargetId":1,"status":"success"}]`
	insert(&model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", StorageUploadResults: both})
	for _, raw := range []string{both, `[{"storageTargetId":1,"status":"failed"}]`, `[{"storageTargetId":11,"status":"success"}]`, `["bad",null]`, "invalid", ""} {
		insert(&model.BackupRecord{TaskID: 1, StorageTargetID: 2, Status: "success", StorageUploadResults: raw})
	}
	for _, id := range []uint{3, 3, 100, 100} {
		insert(&model.ReplicationRecord{BackupRecordID: id, SourceTargetID: 2, DestTargetID: 1, Status: "success"})
	}
	insert(&model.ReplicationRecord{BackupRecordID: 4, SourceTargetID: 2, DestTargetID: 1, Status: "failed"})
	insert(&model.ReplicationRecord{BackupRecordID: 5, SourceTargetID: 2, DestTargetID: 1, Status: "running"})
	insert(&model.RestoreRecord{BackupRecordID: 3, SourceTargetID: 1, Status: "running"})
	insert(&model.RestoreRecord{BackupRecordID: 3, SourceTargetID: 1, Status: "success"})
	want := StorageReferences{ID: 1, Name: item.Name, UpdatedAt: item.UpdatedAt, TaskCount: 3, PrimaryCount: 1, AdditionalCount: 1, ReplicaCount: 1, RunningCount: 2, DetachedCount: 1}
	got, err := s.References(ctx, 1)
	if err != nil || got == nil {
		t.Fatalf("references: %v", err)
	}
	if !got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Fatal("wrong revision")
	}
	want.UpdatedAt = got.UpdatedAt
	if *got != want {
		t.Fatalf("got %+v, want %+v", *got, want)
	}
}
