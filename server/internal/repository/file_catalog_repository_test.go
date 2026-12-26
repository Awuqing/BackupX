package repository

import (
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestFilePointCursorAndProjection(t *testing.T) {
	r := newBackupRecordTestRepository(t)
	ctx := t.Context()
	add := func(status, kind, manifest string) uint {
		t.Helper()
		record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: time.Now(), Status: status, BackupKind: kind, Manifest: manifest,
			SourceSnapshot: "source", FileSize: 25, Locked: true, StoragePath: "object", LogContent: "log", StorageUploadResults: "targets"}
		if err := r.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
		return record.ID
	}
	first := add("success", "full", "")
	add("failed", "full", "ignored")
	add("running", "full", "ignored")
	add("success", "binlog", "ignored")
	last := add("success", "repository", "manifest")
	items, err := r.ListFilePoints(ctx, 1, 0, 1)
	if err != nil || len(items) != 1 || items[0].ID != last || !items[0].HasManifest || !items[0].Locked || items[0].FileSize != 25 {
		t.Fatalf("latest: %+v, %v", items, err)
	}
	add("success", "full", "new")
	items, err = r.ListFilePoints(ctx, 1, last, 20)
	if err != nil || len(items) != 1 || items[0].ID != first || items[0].HasManifest {
		t.Fatalf("older: %+v, %v", items, err)
	}
	if other, err := r.ListFilePoints(ctx, 2, 0, 20); err != nil || len(other) != 0 {
		t.Fatalf("other task: %+v, %v", other, err)
	}
	record, err := r.FindManifest(ctx, last)
	if err != nil || record == nil || record.Manifest != "manifest" || record.SourceSnapshot != "source" || record.StoragePath != "object" ||
		record.LogContent != "" || record.StorageUploadResults != "" || record.Task.ID != 0 || record.StorageTarget.ID != 0 {
		t.Fatalf("manifest projection: %+v, %v", record, err)
	}
	if missing, err := r.FindManifest(ctx, last+10); err != nil || missing != nil {
		t.Fatalf("missing: %+v, %v", missing, err)
	}
}
