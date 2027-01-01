package service

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func TestBackupRecordContentsSortBeforeTruncation(t *testing.T) {
	db := newServiceTestDatabase(t)
	svc := NewBackupRecordService(repository.NewBackupRecordRepository(db), nil, nil)
	// 倒序写入，确保展示上限不影响按路径排序后的首项。
	var manifest backup.Manifest
	for i := backupContentsMaxEntries; i >= 0; i-- {
		manifest.Entries = append(manifest.Entries, backup.ManifestEntry{Path: fmt.Sprintf("data/%06d", i), Size: int64(i)})
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	record := model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", StartedAt: time.Now().UTC(), Manifest: string(raw)}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	contents, err := svc.ListContents(t.Context(), record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !contents.Truncated || contents.Total != len(manifest.Entries) || len(contents.Entries) != backupContentsMaxEntries {
		t.Fatalf("truncated=%t total=%d returned=%d", contents.Truncated, contents.Total, len(contents.Entries))
	}
	for i, entry := range contents.Entries {
		if entry.Path != fmt.Sprintf("data/%06d", i) || entry.Size != int64(i) {
			t.Fatalf("entry %d: %+v", i, entry)
		}
	}
}

func TestBackupRecordHistoryStream(t *testing.T) {
	db := newServiceTestDatabase(t)
	svc := NewBackupRecordService(repository.NewBackupRecordRepository(db), nil, backup.NewLogHub())
	record := model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "failed", StartedAt: time.Now().UTC()}
	if err := db.Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	stream, stop, err := svc.SubscribeLogs(t.Context(), record.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	select {
	case event, ok := <-stream:
		if !ok || !event.Completed || event.RecordID != record.ID || event.Status != "failed" {
			t.Fatalf("terminal event: %+v, ok=%v", event, ok)
		}
	default:
		t.Fatal("expected buffered terminal event")
	}
	select {
	case _, ok := <-stream:
		if ok {
			t.Fatal("duplicate terminal event")
		}
	default:
		t.Fatal("history stream must close")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		ctx  context.Context
		id   uint
		code string
	}{
		{t.Context(), record.ID + 1, "BACKUP_RECORD_NOT_FOUND"},
		{ctx, record.ID, "BACKUP_RECORD_GET_FAILED"},
	} {
		ch, release, err := svc.SubscribeLogs(tc.ctx, tc.id, 1)
		expectTaskFailure(t, err, tc.code)
		if ch != nil || release != nil {
			t.Fatal("unexpected subscription on lookup error")
		}
		_, err = svc.ListContents(tc.ctx, tc.id)
		expectTaskFailure(t, err, tc.code)
	}
}
