package repository

import (
	"backupx/server/internal/model"
	"testing"
	"time"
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
	// 预览和页面跳转必须找到完全相同的记录，即使有重复的目标编号。
	records := NewBackupRecordRepository(s.db)
	filter := BackupRecordListOptions{AdditionalTargetID: &item.ID, SummaryOnly: true, Limit: 1}
	matches, err := records.List(ctx, filter)
	if err != nil || len(matches) != 1 || matches[0].ID != 2 {
		t.Fatalf("additional writes: %d %v", len(matches), err)
	}
	counts, err := records.CountByStatus(ctx, filter)
	if err != nil || counts["success"] != 1 {
		t.Fatalf("status counts: %v %v", counts, err)
	}
	filter.StorageTargetID = &item.ID
	if matches, err := records.List(ctx, filter); err != nil || len(matches) != 0 {
		t.Fatal("primary included as additional copy")
	}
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

func TestStorageDeleteRechecksDependenciesAndRevision(t *testing.T) {
	for _, tc := range []struct {
		name       string
		dependency any
		detached   bool
	}{
		{"legacy", &model.BackupTask{Name: "legacy", StorageTargetID: 1}, false},
		{"direct", &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success"}, false},
		{"other copy", &model.BackupRecord{TaskID: 1, StorageTargetID: 2, StorageUploadResults: `[{"storageTargetId":1,"status":"success"}]`}, false},
		{"replication", &model.ReplicationRecord{BackupRecordID: 1, DestTargetID: 1, Status: "success"}, false},
		{"pending", &model.ReplicationRecord{BackupRecordID: 3, DestTargetID: 1, Status: "running"}, false},
		{"in-flight direct", &model.BackupRecord{TaskID: 1, StorageTargetID: 2, PlannedTargetIDs: "2,1", Status: "running"}, false},
		{"other plan", &model.BackupRecord{TaskID: 1, StorageTargetID: 2, PlannedTargetIDs: "2,11,21", Status: "running"}, true},
		{"failed direct", &model.BackupRecord{TaskID: 1, StorageTargetID: 2, PlannedTargetIDs: "2,1", Status: "failed"}, true},
		{"restore", &model.RestoreRecord{BackupRecordID: 1, SourceTargetID: 1, Status: "running"}, false},
		{"retained history", &model.ReplicationRecord{BackupRecordID: 3, DestTargetID: 1, Status: "success"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStorageTestRepository(t)
			ctx := t.Context()
			item := &model.StorageTarget{Name: "archive", Type: "local_disk", ConfigCiphertext: "fixture"}
			if err := s.Create(ctx, item); err != nil {
				t.Fatal(err)
			}
			if err := s.db.Create(&model.BackupRecord{TaskID: 1, StorageTargetID: 2, Status: "success"}).Error; err != nil {
				t.Fatal(err)
			}
			before, err := s.References(ctx, item.ID)
			if err != nil || before == nil || !before.CanDelete {
				t.Fatalf("unused: %+v %v", before, err)
			}
			obsolete := before.UpdatedAt.Add(-time.Second)
			if ok, err := s.DeleteIfUnused(ctx, item.ID, &obsolete); err != nil || ok {
				t.Fatalf("deleted stale target: %v %v", ok, err)
			}
			if err := s.db.Create(tc.dependency).Error; err != nil {
				t.Fatal(err)
			}
			after, err := s.References(ctx, item.ID)
			if err != nil || after == nil || after.CanDelete != tc.detached {
				t.Fatalf("incorrect preview: %+v %v", after, err)
			}
			if ok, err := s.DeleteIfUnused(ctx, item.ID, &before.UpdatedAt); err != nil || ok != tc.detached {
				t.Fatalf("unexpected delete: %v %v", ok, err)
			}
			saved, err := s.FindByID(ctx, item.ID)
			if err != nil || (saved == nil) != tc.detached {
				t.Fatal("unexpected storage state")
			}
		})
	}
}
