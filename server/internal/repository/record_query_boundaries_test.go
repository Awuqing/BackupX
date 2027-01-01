package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestBackupRecordUTCWindowAndIncrementalCheckpoint(t *testing.T) {
	db := newBackupTaskTestRepository(t).db
	repo := NewBackupRecordRepository(db)
	ctx := t.Context()
	cutoff := time.Date(2026, 2, 14, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	var latest model.BackupRecord
	for i := -1; i <= 10; i++ {
		latest = model.BackupRecord{TaskID: 3, StorageTargetID: 1, StartedAt: cutoff.UTC().Add(time.Duration(i) * time.Minute), Status: model.BackupRecordStatusSuccess}
		if i == 10 {
			latest.Status = model.BackupRecordStatusRunning
		}
		if err := repo.Create(ctx, &latest); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := repo.CountSince(ctx, cutoff); err != nil || n != 11 {
		t.Fatalf("inclusive window: %d, %v", n, err)
	}
	if n, err := repo.CountSuccessSince(ctx, cutoff); err != nil || n != 10 {
		t.Fatalf("completed window: %d, %v", n, err)
	}
	if ok, err := repo.ReserveBase(ctx, latest.ID, 1, model.BackupKindFull); err == nil || ok {
		t.Fatal("full backup incorrectly reserved a base")
	}
	patch := model.BackupRecord{ID: latest.ID, Status: latest.Status, BackupKind: model.BackupKindBinlog, BaseRecordID: 1, MySQLCheckpoint: "bin.000012:456"}
	if ok, err := repo.UpdateRunning(ctx, &patch, "checkpoint\n"); err != nil || !ok {
		t.Fatalf("checkpoint: %v %v", ok, err)
	}
	if ok, err := repo.UpdateRunning(ctx, &model.BackupRecord{ID: latest.ID, Status: latest.Status}, "next"); err != nil || !ok {
		t.Fatalf("follow-up log: %v %v", ok, err)
	}
	saved, err := repo.FindByID(ctx, latest.ID)
	if err != nil || saved == nil || saved.MySQLCheckpoint != patch.MySQLCheckpoint || saved.BaseRecordID != patch.BaseRecordID || saved.BackupKind != patch.BackupKind || saved.LogContent != "checkpoint\nnext" {
		t.Fatalf("checkpoint metadata lost: %+v, %v", saved, err)
	}
	recent, err := repo.ListRecent(ctx, 0)
	if err != nil || len(recent) != 10 || recent[0].ID != latest.ID || recent[0].MySQLCheckpoint != "" || recent[0].LogContent != "" {
		t.Fatalf("default recent summaries: %d, %v", len(recent), err)
	}
}

func TestLatestVerificationAndScopedRecordPagination(t *testing.T) {
	db := newBackupTaskTestRepository(t).db
	verify, replicate := NewVerificationRecordRepository(db), NewReplicationRecordRepository(db)
	ctx := t.Context()
	taskID := uint(7)
	if row, err := verify.FindLatestByTask(ctx, taskID); err != nil || row != nil {
		t.Fatalf("empty verification history: %v, %v", row, err)
	}
	base := time.Now().UTC().Truncate(time.Second)
	for i, offset := range []int{2, 4, 1, 3} {
		id := taskID
		if offset == 4 {
			id++
		}
		start := base.Add(time.Duration(offset) * time.Hour)
		v := &model.VerificationRecord{TaskID: id, BackupRecordID: uint(i + 1), StartedAt: start, LogContent: "private"}
		p := &model.ReplicationRecord{TaskID: id, BackupRecordID: uint(i + 1), StartedAt: start}
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
	}
	newest, err := verify.FindLatestByTask(ctx, taskID)
	if err != nil || newest == nil || newest.BackupRecordID != 4 {
		t.Fatalf("latest: %+v %v", newest, err)
	}
	rows, err := verify.List(ctx, VerificationRecordListOptions{TaskID: &taskID, Offset: 1, Limit: 1})
	if err != nil || len(rows) != 1 || rows[0].BackupRecordID != 1 || rows[0].LogContent != "" {
		t.Fatalf("verification page: %+v %v", rows, err)
	}
	replicas, err := replicate.List(ctx, ReplicationRecordListOptions{TaskID: &taskID, Offset: 1, Limit: 1})
	if err != nil || len(replicas) != 1 || replicas[0].BackupRecordID != 1 {
		t.Fatalf("replication page: %+v %v", replicas, err)
	}
	for _, count := range []func(context.Context) (int64, error){verify.Count, replicate.Count} {
		if n, err := count(ctx); err != nil || n != 4 {
			t.Fatalf("unfiltered count after paging: %d, %v", n, err)
		}
	}
}

func TestCancelledRecordQueriesReturnErrorsInsteadOfEmptyHistory(t *testing.T) {
	db := newBackupTaskTestRepository(t).db
	backups := NewBackupRecordRepository(db)
	verify, replicate := NewVerificationRecordRepository(db), NewReplicationRecordRepository(db)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check := func(_ any, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation: %v", err)
		}
	}
	now := time.Now()
	check(backups.ListRecent(ctx, 1))
	check(backups.FindExecution(ctx, 1))
	check(backups.FindRunningByTaskAndNode(ctx, 1, 1))
	check(backups.ListByTask(ctx, 1))
	check(backups.LatestFull(ctx, 1, 1))
	check(backups.ListSuccessfulByTask(ctx, 1))
	check(backups.Count(ctx))
	check(backups.CountSince(ctx, now))
	check(backups.CountSuccessSince(ctx, now))
	check(backups.TimelineSince(ctx, now))
	check(backups.NodeRunsSince(ctx, now))
	check(backups.RunningNodeCounts(ctx))
	check(verify.List(ctx, VerificationRecordListOptions{}))
	check(verify.FindByID(ctx, 1))
	check(verify.FindLatestByTask(ctx, 1))
	check(verify.Count(ctx))
	check(replicate.FindByID(ctx, 1))
	check(replicate.List(ctx, ReplicationRecordListOptions{}))
	check(replicate.Count(ctx))
	if _, _, err := backups.TargetRecordUsage(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("usage: %v", err)
	}
	if err := backups.AppendCompletionLog(ctx, 1, "done"); !errors.Is(err, context.Canceled) {
		t.Fatalf("log update: %v", err)
	}
	if err := backups.Update(ctx, &model.BackupRecord{ID: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("record update: %v", err)
	}
}
