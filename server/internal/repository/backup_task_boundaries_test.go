package repository

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

func TestTaskFiltersSeparateVerificationAndBackupSchedules(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := t.Context()
	empty, err := repo.DistinctTags(ctx)
	if err != nil || len(empty) != 0 {
		t.Fatalf("tags on an empty database: %v, %v", empty, err)
	}
	tasks := []model.BackupTask{
		{Name: "backup", Type: "file", Enabled: true, CronExpr: "@daily", VerifyCronExpr: "@weekly", Tags: " local,\tdaily ,local,\n ,"},
		{Name: "verify", Type: "mysql", Enabled: true, VerifyEnabled: true, VerifyCronExpr: "@weekly", Tags: "daily,\r数据库\n"},
		{Name: "paused", Type: "mysql", CronExpr: "@daily", VerifyEnabled: true, VerifyCronExpr: "@weekly", Tags: " archive\t"},
		{Name: "manual", Type: "file", Enabled: true, VerifyEnabled: true},
		{Name: "both", Type: "file", Enabled: true, CronExpr: "@weekly", VerifyEnabled: true, VerifyCronExpr: "@monthly"},
	}
	for i := range tasks {
		tasks[i].StorageTargetID = 1
		if err := repo.Create(ctx, &tasks[i]); err != nil {
			t.Fatal(err)
		}
	}
	tags, err := repo.DistinctTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(tags)
	if !slices.Equal(tags, []string{"archive", "daily", "local", "数据库"}) || len(splitTags("")) != 0 {
		t.Fatalf("unique nonempty tags: %q", tags)
	}
	check := func(items []model.BackupTask, err error, want ...string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(items))
		for i, task := range items {
			got[i] = task.Name
			if len(task.StorageTargets) != 1 || task.StorageTargets[0].ID != 1 {
				t.Fatalf("%s: storage target not loaded", task.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got tasks %q, want %q", got, want)
		}
	}
	rows, err := repo.ListSchedulable(ctx)
	check(rows, err, "backup", "both")
	rows, err = repo.ListVerifySchedulable(ctx)
	check(rows, err, "verify", "both")
	enabled := false
	rows, err = repo.List(ctx, BackupTaskListOptions{Type: "mysql", Enabled: &enabled})
	check(rows, err, "paused")
	enabled = true
	rows, err = repo.List(ctx, BackupTaskListOptions{Type: "mysql", Enabled: &enabled})
	check(rows, err, "verify")
}

func TestScheduleEditAdvancesRevisionAcrossClockRollback(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := t.Context()
	task := &model.BackupTask{
		Name: "future", Type: "mysql", Enabled: true, StorageTargetID: 1, CronExpr: "@monthly",
		VerifyEnabled: true, VerifyCronExpr: "@weekly",
	}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	// Simulate an existing revision written before the system clock moved back.
	if err := repo.db.Model(&model.BackupTask{}).Where("id = ?", task.ID).UpdateColumn("updated_at", time.Now().UTC().Add(48*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindTaskSchedule(ctx, task.ID, "invalid"); err == nil {
		t.Fatal("read accepted an unknown schedule kind")
	}
	if ok, err := repo.UpdateTaskSchedule(ctx, task, "invalid", "@hourly"); err == nil || ok {
		t.Fatal("update accepted an unknown schedule kind")
	}
	before, err := repo.FindTaskSchedule(ctx, task.ID, "verify")
	if err != nil || before == nil || !before.UpdatedAt.After(time.Now()) {
		t.Fatalf("future schedule revision: %v, %v", before, err)
	}
	if ok, err := repo.UpdateTaskSchedule(ctx, before, "verify", "@daily"); err != nil || !ok {
		t.Fatalf("first update: %v, %v", ok, err)
	}
	if ok, err := repo.UpdateTaskSchedule(ctx, before, "verify", "@hourly"); err != nil || ok {
		t.Fatalf("stale update: %v, %v", ok, err)
	}
	after, err := repo.FindByID(ctx, task.ID)
	if err != nil || after == nil || !after.UpdatedAt.After(before.UpdatedAt) || after.CronExpr != "@monthly" || after.VerifyCronExpr != "@daily" {
		t.Fatalf("updated task: %v, %v", after, err)
	}
}

func TestTaskCancelledQueriesDoNotReportMissingOrEmptyResults(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check := func(_ any, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation, got %v", err)
		}
	}
	check(repo.List(ctx, BackupTaskListOptions{}))
	check(repo.FindByID(ctx, 1))
	check(repo.FindByName(ctx, "missing"))
	check(repo.FindTaskSchedule(ctx, 1, "backup"))
	check(repo.ListCalendarTasks(ctx, 0))
	check(repo.ListSLASnapshots(ctx))
	check(repo.ListByNodeID(ctx, 0))
	check(repo.ListSchedulable(ctx))
	check(repo.ListVerifySchedulable(ctx))
	check(repo.FixedNodeTaskCounts(ctx))
	check(repo.Count(ctx))
	check(repo.CountEnabled(ctx))
	check(repo.CountByStorageTargetID(ctx, 1))
	check(repo.DistinctTags(ctx))
	check(repo.RemovalStats(ctx, []uint{1}))
	if stats, err := repo.RemovalStats(ctx, nil); err != nil || stats == nil || len(stats) != 0 {
		t.Fatalf("empty selection should need no database read: %v, %v", stats, err)
	}
}

func TestTaskWriteFailuresPreserveOriginalAssociations(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := t.Context()
	first := model.BackupTask{Name: "original", Type: "file", Enabled: true, StorageTargetID: 1}
	if err := repo.Create(ctx, &first); err != nil {
		t.Fatal(err)
	}
	second := model.BackupTask{Name: first.Name, Type: "file", StorageTargetID: 1}
	if err := repo.Create(ctx, &second); err == nil {
		t.Fatal("duplicate name accepted")
	}
	second = model.BackupTask{Name: "other", Type: "file", StorageTargetID: 1}
	if err := repo.Create(ctx, &second); err != nil {
		t.Fatal(err)
	}
	second.Name = first.Name
	second.StorageTargets = []model.StorageTarget{{ID: 99}}
	if err := repo.Update(ctx, &second); err == nil || errors.Is(err, ErrTaskTargetMissing) {
		t.Fatalf("expected duplicate-name update failure: %v", err)
	}
	// 模拟清理期间数据库拒绝删除，核对原任务与存储关联仍可用于下次重试。
	if err := repo.db.Exec("CREATE TRIGGER block_task_delete BEFORE DELETE ON backup_tasks BEGIN SELECT RAISE(ABORT, 'busy'); END").Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, second.ID); err == nil {
		t.Fatal("delete failure was ignored")
	}
	saved, err := repo.FindByID(ctx, second.ID)
	if err != nil || saved == nil || saved.Name != "other" || len(saved.StorageTargets) != 1 || saved.StorageTargets[0].ID != 1 {
		t.Fatalf("saved task changed: %v, %v", saved, err)
	}
}

func TestRunStatusRejectsSupersededStartAndIgnoresLateCompletion(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := t.Context()
	task := &model.BackupTask{Name: "sequence", Type: "file", Enabled: true, StorageTargetID: 1}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	old := model.BackupRecord{TaskID: task.ID, Status: model.BackupRecordStatusRunning, StartedAt: now.Add(-time.Hour)}
	current := model.BackupRecord{TaskID: task.ID, Status: model.BackupRecordStatusRunning, StartedAt: now}
	for _, r := range []*model.BackupRecord{&old, &current} {
		if err := repo.db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.UpdateRunStatus(ctx, &current); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateRunStatus(ctx, &old); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("stale start: %v", err)
	}
	old.Status = model.BackupRecordStatusSuccess
	if err := repo.UpdateRunStatus(ctx, &old); err != nil {
		t.Fatalf("late completion: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	current.Status = model.BackupRecordStatusSuccess
	if err := repo.UpdateRunStatus(cancelled, &current); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled update: %v", err)
	}
	saved, err := repo.FindByID(ctx, task.ID)
	if err != nil || saved == nil || saved.LastStatus != model.BackupRecordStatusRunning || saved.LastRunAt == nil || !saved.LastRunAt.Equal(now) {
		t.Fatalf("latest run was overwritten: %v, %v", saved, err)
	}
}
