package repository

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
)

// 列表查询应省略 Manifest 列（避免拖出大 JSON），而 FindByID 仍保留（内容浏览/差异基线需要）。
func TestListSuccessfulByTaskOmitsManifest(t *testing.T) {
	ctx := context.Background()
	repo := newBackupRecordTestRepository(t)
	rec := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", BackupKind: model.BackupKindFull, Manifest: `{"entries":[{"p":"x"}]}`, StartedAt: time.Now().UTC()}
	if err := repo.Create(ctx, rec); err != nil {
		t.Fatalf("create: %v", err)
	}

	items, err := repo.ListSuccessfulByTask(ctx, 1)
	if err != nil {
		t.Fatalf("ListSuccessfulByTask: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("expected at least one record")
	}
	for _, it := range items {
		if it.Manifest != "" {
			t.Fatalf("ListSuccessfulByTask must omit Manifest, got %q", it.Manifest)
		}
	}

	full, err := repo.FindByID(ctx, rec.ID)
	if err != nil || full == nil {
		t.Fatalf("FindByID: %v / %v", full, err)
	}
	if full.Manifest == "" {
		t.Fatal("FindByID must retain Manifest (browse/diff depend on it)")
	}
}

func TestLatestFullLoadsOnlyMatchingBaseline(t *testing.T) {
	ctx := context.Background()
	repo := newBackupRecordTestRepository(t)
	for i, item := range []model.BackupRecord{
		{Status: "success", BackupKind: "full"},
		{Status: "success", BackupKind: "full", Manifest: "current", MySQLCheckpoint: "point", LogContent: "large"},
		{Status: "success", BackupKind: "full", NodeID: 2},
		{Status: "failed", BackupKind: "full"},
		{Status: "success", BackupKind: "differential"},
	} {
		item.TaskID, item.StorageTargetID = 1, 1
		item.StartedAt = time.Now().UTC().Add(time.Minute * time.Duration(i))
		if err := repo.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	if row, err := repo.LatestFull(ctx, 1, 0); err != nil || row == nil || row.Manifest != "current" || row.MySQLCheckpoint != "point" || row.LogContent != "" {
		t.Fatalf("loaded wrong baseline: %+v %v", row, err)
	}
	if row, err := repo.LatestFull(ctx, 1, 3); err != nil || row != nil {
		t.Fatalf("unexpected baseline: %+v %v", row, err)
	}
}

func TestReserveBaseOnlyForMatchingLiveRecords(t *testing.T) {
	ctx := context.Background()
	repo := newBackupRecordTestRepository(t)
	add := func(nodeID uint, status string) uint {
		t.Helper()
		item := model.BackupRecord{TaskID: 1, NodeID: nodeID, StorageTargetID: 1, StartedAt: time.Now().UTC(), Status: status, BackupKind: "full", StoragePath: "base.tar", LogContent: "preserve"}
		if err := repo.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	base, other, child := add(0, "success"), add(2, "success"), add(0, "running")
	check := func(id, baseID uint, kind string, want bool) {
		t.Helper()
		if ok, err := repo.ReserveBase(ctx, id, baseID, kind); err != nil || ok != want {
			t.Fatalf("reserve %d -> %d: %v, %v", id, baseID, ok, err)
		}
	}
	check(child, other, "differential", false)
	check(child, add(0, "failed"), "differential", false)
	check(child, 9999, "binlog", false)
	check(add(0, "failed"), base, "binlog", false)
	release := repo.TryRemove(base)
	check(child, base, "differential", false)
	release()
	check(child, base, "differential", true)
	check(child, base, "differential", true)
	check(child, add(0, "success"), "differential", false)
	check(add(0, "running"), base, "binlog", true)
	if count, err := repo.CountDependentDifferentials(ctx, base); err != nil || count != 2 {
		t.Fatalf("expected 2 active dependents, got %d, %v", count, err)
	}
	if row, err := repo.FindByID(ctx, child); err != nil || row == nil || row.LogContent != "preserve" || row.Status != "running" || row.BaseRecordID != base {
		t.Fatalf("unexpected child: %+v, %v", row, err)
	}
}

// 只统计成功或运行中且依赖给定全量的备份。
func TestCountDependentDifferentials(t *testing.T) {
	ctx := context.Background()
	repo := newBackupRecordTestRepository(t)
	now := time.Now().UTC()
	base := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", BackupKind: model.BackupKindFull, StartedAt: now}
	if err := repo.Create(ctx, base); err != nil {
		t.Fatalf("create base: %v", err)
	}
	mk := func(status, kind string, baseID uint) {
		if err := repo.Create(ctx, &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: status, BackupKind: kind, BaseRecordID: baseID, StartedAt: now}); err != nil {
			t.Fatalf("create dependent: %v", err)
		}
	}
	mk(model.BackupRecordStatusSuccess, model.BackupKindDifferential, base.ID) // 计入
	mk(model.BackupRecordStatusSuccess, model.BackupKindDifferential, base.ID) // 计入
	mk(model.BackupRecordStatusFailed, model.BackupKindDifferential, base.ID)  // 失败 → 不计
	mk(model.BackupRecordStatusSuccess, model.BackupKindDifferential, 99999)   // 依赖其他全量 → 不计

	n, err := repo.CountDependentDifferentials(ctx, base.ID)
	if err != nil {
		t.Fatalf("CountDependentDifferentials: %v", err)
	}
	if n != 2 {
		t.Fatalf("want 2 dependent successful differentials, got %d", n)
	}
}

func TestCanRemoveRequiresUnlockedTerminalRecordWithNoReaders(t *testing.T) {
	ctx := context.Background()
	repo := newBackupRecordTestRepository(t)
	record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "running", StartedAt: time.Now().UTC()}
	if err := repo.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	assertAllowed := func(want bool) {
		t.Helper()
		got, err := repo.CanRemove(ctx, record.ID)
		if err != nil || got != want {
			t.Fatalf("CanRemove=%v; want %v: %v", got, want, err)
		}
	}
	assertAllowed(false)
	record.Status = "success"
	if err := repo.Update(ctx, record); err != nil {
		t.Fatal(err)
	}
	assertAllowed(true)
	for _, locked := range []bool{true, false} {
		if _, err := repo.SetLocked(ctx, record.ID, locked); err != nil {
			t.Fatal(err)
		}
		assertAllowed(!locked)
	}
	for _, reader := range []any{
		&model.RestoreRecord{BackupRecordID: record.ID, TaskID: 1, Status: "running"},
		&model.VerificationRecord{BackupRecordID: record.ID, TaskID: 1, Status: "running"},
		&model.ReplicationRecord{BackupRecordID: record.ID, TaskID: 1, SourceTargetID: 1, DestTargetID: 1, Status: "running"},
	} {
		if err := repo.db.Create(reader).Error; err != nil {
			t.Fatal(err)
		}
		assertAllowed(false)
		if err := repo.db.Model(reader).Update("status", "success").Error; err != nil {
			t.Fatal(err)
		}
		assertAllowed(true)
	}
	if err := repo.Delete(ctx, record.ID); err != nil {
		t.Fatal(err)
	}
	assertAllowed(false)
}
