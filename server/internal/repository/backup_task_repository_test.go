package repository

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/model"
)

func newBackupTaskTestRepository(t *testing.T) *GormBackupTaskRepository {
	t.Helper()
	log, err := logger.New(config.LogConfig{Level: "error"})
	if err != nil {
		t.Fatalf("logger.New returned error: %v", err)
	}
	db, err := database.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "backupx.db")}, log)
	if err != nil {
		t.Fatalf("database.Open returned error: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB returned error: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Create(&model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "{}", ConfigVersion: 1, LastTestStatus: "unknown"}).Error; err != nil {
		t.Fatalf("seed storage target error: %v", err)
	}
	return NewBackupTaskRepository(db)
}

func TestTaskRemovalStatsIncludeActivityAndCountFilesOnce(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := context.Background()
	records := []model.BackupRecord{
		{TaskID: 2, Status: "success", FileSize: 100, Locked: true},
		{TaskID: 2, Status: "success", FileSize: 150},
		{TaskID: 2, Status: "running", FileSize: 12},
		{TaskID: 2, Status: "failed", FileSize: 70},
		{TaskID: 7, Status: "success", FileSize: 99},
	}
	if err := repo.db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}
	for _, op := range []any{
		&model.RestoreRecord{BackupRecordID: records[1].ID, TaskID: 2, Status: "running"},
		&model.VerificationRecord{BackupRecordID: records[1].ID, TaskID: 2, Status: "running"},
	} {
		if err := repo.db.Create(op).Error; err != nil {
			t.Fatal(err)
		}
	}
	stats, err := repo.RemovalStats(ctx, []uint{2, 3})
	want := TaskRemovalStats{TaskID: 2, LatestID: records[3].ID, RecordCount: 4, TotalSize: 250, LockedCount: 1, RunningCount: 2}
	if err != nil || len(stats) != 1 || stats[2] != want {
		t.Fatalf("removal stats: %+v, %v", stats, err)
	}
}

func TestCreatePreservesDisabledBackupTask(t *testing.T) {
	ctx := context.Background()
	repo := newBackupTaskTestRepository(t)
	task := &model.BackupTask{Name: "paused", Type: "file", Enabled: false, StorageTargetID: 1, CronExpr: "0 0 * * *"}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored == nil || stored.Enabled || task.Enabled {
		t.Fatal("disabled task was activated on creation")
	}
	list, err := repo.ListSchedulable(ctx)
	if err != nil || len(list) != 0 {
		t.Fatalf("unexpected schedulable tasks: count=%d error=%v", len(list), err)
	}
}

func TestListCalendarTasksIncludesUnscheduledTasksAndFiltersByID(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	node := model.Node{Name: "master", IsLocal: true, Token: "test-node"}
	if err := repo.db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	paused := model.BackupTask{Name: "paused", Type: "file", StorageTargetID: 1, NodeID: node.ID, CronExpr: "@daily",
		Tags: "prod", VerifyEnabled: true, VerifyCronExpr: "@weekly", VerifyMode: "quick", MaintenanceWindows: "time=01:00-04:00"}
	manual := model.BackupTask{Name: "manual", Type: "mysql", Enabled: true, StorageTargetID: 1, NodePoolTag: "db"}
	for _, task := range []*model.BackupTask{&paused, &manual} {
		if err := repo.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	want := CalendarTask{ID: paused.ID, Name: "paused", Type: "file", NodeID: node.ID, NodeName: node.Name, NodeLocal: true,
		CronExpr: "@daily", Tags: "prod", VerifyEnabled: true, VerifyCronExpr: "@weekly", VerifyMode: "quick", MaintenanceWindows: "time=01:00-04:00"}
	items, err := repo.ListCalendarTasks(ctx, 0)
	if err != nil || len(items) != 2 || !items[0].UpdatedAt.Equal(paused.UpdatedAt) || items[0].UpdatedAt.IsZero() {
		t.Fatalf("task revisions: %+v, %v", items, err)
	}
	want.UpdatedAt = items[0].UpdatedAt
	if items[0] != want || !items[1].Enabled || items[1].NodePoolTag != "db" || items[1].NodeLocal {
		t.Fatalf("all tasks: %+v, %v", items, err)
	}
	one, err := repo.ListCalendarTasks(ctx, manual.ID)
	if err != nil || len(one) != 1 || one[0] != items[1] {
		t.Fatalf("filtered tasks: %+v, %v", one, err)
	}
	empty, err := repo.ListCalendarTasks(ctx, manual.ID+1)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("missing task: %+v, %v", empty, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.ListCalendarTasks(canceled, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled query: %v", err)
	}
}

func TestStorageReferencesIncludeReplicaOnlyAndLegacyTasks(t *testing.T) {
	ctx := context.Background()
	repo := newBackupTaskTestRepository(t)
	for _, id := range []uint{2, 12, 23} {
		if err := repo.db.Create(&model.StorageTarget{ID: id, Name: fmt.Sprintf("replica-%d", id), Type: "local_disk", ConfigCiphertext: "{}"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, task := range []*model.BackupTask{
		{Name: "multi", StorageTargetID: 1, ReplicationTargetIDs: "12, 2,23"},
		{Name: "other", StorageTargetID: 1, ReplicationTargetIDs: "12,23"},
	} {
		if err := repo.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.db.Where("backup_task_id = ?", 2).Delete(&model.BackupTaskStorageTarget{}).Error; err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uint]int64{1: 2, 2: 1, 3: 0, 12: 2, 23: 2} {
		if count, err := repo.CountByStorageTargetID(ctx, id); err != nil || count != want {
			t.Fatalf("target %d got %d, want %d: %v", id, count, want, err)
		}
	}
}

func TestBackupTaskRepositoryCRUD(t *testing.T) {
	ctx := context.Background()
	repo := newBackupTaskTestRepository(t)
	task := &model.BackupTask{
		Name:            "website",
		Type:            "file",
		Enabled:         true,
		SourcePath:      "/srv/www/site",
		StorageTargetID: 1,
		RetentionDays:   30,
		Compression:     "gzip",
		MaxBackups:      10,
		LastStatus:      "idle",
	}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	stored, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	if stored == nil || stored.Name != "website" {
		t.Fatalf("unexpected stored task: %#v", stored)
	}
	stored.Enabled = false
	stored.CronExpr = "0 3 * * *"
	if err := repo.Update(ctx, stored); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	schedulable, err := repo.ListSchedulable(ctx)
	if err != nil {
		t.Fatalf("ListSchedulable returned error: %v", err)
	}
	if len(schedulable) != 0 {
		t.Fatalf("expected disabled task not schedulable, got %d", len(schedulable))
	}
	stored.Enabled = true
	if err := repo.Update(ctx, stored); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	schedulable, err = repo.ListSchedulable(ctx)
	if err != nil {
		t.Fatalf("ListSchedulable returned error: %v", err)
	}
	if len(schedulable) != 1 {
		t.Fatalf("expected one schedulable task, got %d", len(schedulable))
	}
	count, err := repo.CountByStorageTargetID(ctx, 1)
	if err != nil {
		t.Fatalf("CountByStorageTargetID returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected referenced task count 1, got %d", count)
	}
	if err := repo.Delete(ctx, task.ID); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
	deleted, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("FindByID after delete returned error: %v", err)
	}
	if deleted != nil {
		t.Fatalf("expected task deleted, got %#v", deleted)
	}
}

func TestTaskNodeQueriesGroupUnassignedTasksAndExcludePoolsFromFixedCounts(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := t.Context()
	node := model.Node{Name: "remote", Token: "test-node"}
	if err := repo.db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	tasks := []model.BackupTask{
		{Name: "master", Type: "file", StorageTargetID: 1},
		{Name: "also-master", Type: "file", StorageTargetID: 1},
		{Name: "pool", Type: "file", StorageTargetID: 1, NodePoolTag: "db"},
		{Name: "remote", Type: "file", StorageTargetID: 1, NodeID: node.ID},
	}
	if err := repo.db.Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Model(&tasks[0]).UpdateColumn("node_id", nil).Error; err != nil {
		t.Fatal(err)
	}
	counts, err := repo.FixedNodeTaskCounts(ctx)
	if err != nil || len(counts) != 2 || counts[0] != 2 || counts[node.ID] != 1 {
		t.Fatalf("fixed tasks: %v, %v", counts, err)
	}
	unbound, err := repo.ListByNodeID(ctx, 0)
	if err != nil || len(unbound) != 3 || unbound[0].NodeID != 0 || unbound[2].NodePoolTag != "db" {
		t.Fatalf("unassigned tasks: %d, %v", len(unbound), err)
	}
	fixed, err := repo.ListByNodeID(ctx, node.ID)
	if err != nil || len(fixed) != 1 || fixed[0].Node.ID != node.ID {
		t.Fatalf("remote tasks: %d, %v", len(fixed), err)
	}
}

func TestBackupTaskRepositoryUpdateCanClearNodeIDAfterPreload(t *testing.T) {
	ctx := context.Background()
	repo := newBackupTaskTestRepository(t)
	remoteNode := &model.Node{Name: "edge-1", Token: "edge-token", Status: model.NodeStatusOnline, IsLocal: false}
	if err := repo.db.WithContext(ctx).Create(remoteNode).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	task := &model.BackupTask{
		Name:            "pooled-source",
		Type:            "file",
		Enabled:         true,
		SourcePath:      "/srv/www/site",
		StorageTargetID: 1,
		NodeID:          remoteNode.ID,
		RetentionDays:   30,
		Compression:     "gzip",
		MaxBackups:      10,
		LastStatus:      "idle",
	}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	loaded, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	if loaded == nil || loaded.Node.ID != remoteNode.ID {
		t.Fatalf("expected preloaded node %d, got %#v", remoteNode.ID, loaded)
	}
	loaded.NodeID = 0
	loaded.NodePoolTag = "db"
	if err := repo.Update(ctx, loaded); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	stored, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("FindByID after update returned error: %v", err)
	}
	if stored.NodeID != 0 {
		t.Fatalf("expected NodeID to be cleared, got %d", stored.NodeID)
	}
	if stored.NodePoolTag != "db" {
		t.Fatalf("expected NodePoolTag db, got %q", stored.NodePoolTag)
	}
}

func TestTaskEditPreservesRunStatusAndDoesNotRecreateDeletedTask(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := context.Background()
	task := &model.BackupTask{Name: "web", Type: "file", Enabled: true, StorageTargetID: 1}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	draft, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	record := &model.BackupRecord{TaskID: task.ID, Status: "running", StartedAt: time.Now().UTC(), StorageTargetID: 1}
	if err := repo.db.Create(record).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateRunStatus(ctx, record); err != nil {
		t.Fatal(err)
	}
	draft.Enabled = false
	draft.Name = "new"
	if err := repo.Update(ctx, draft); err != nil {
		t.Fatal(err)
	}
	updated, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.LastRunAt == nil || !updated.LastRunAt.Equal(record.StartedAt) || updated.LastStatus != "running" || updated.Enabled || updated.Name != "new" {
		t.Fatalf("lost run or edit: at=%v status=%s enabled=%v name=%s", updated.LastRunAt, updated.LastStatus, updated.Enabled, updated.Name)
	}
	if err := repo.Delete(ctx, task.ID); err == nil {
		t.Fatal("deleted task with a running backup")
	}
	if err := repo.db.Delete(record).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.Delete(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	var references int64
	if err := repo.db.Model(&model.BackupTaskStorageTarget{}).Where("backup_task_id = ?", task.ID).Count(&references).Error; err != nil || references != 0 {
		t.Fatalf("storage associations left after removal: %d, %v", references, err)
	}
	if err := repo.Update(ctx, draft); err == nil {
		t.Fatal("stale edit unexpectedly succeeded")
	}
	record.Status = "failed"
	if err := repo.UpdateRunStatus(ctx, record); err != nil {
		t.Fatal(err)
	}
	if found, err := repo.FindByID(ctx, task.ID); err != nil || found != nil {
		t.Fatalf("deleted task reappeared: %v", err)
	}
}

func TestTaskEditRollsBackWithStorageAssociations(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := context.Background()
	task := &model.BackupTask{Name: "before", Type: "file", Enabled: true, StorageTargetID: 1}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	target := &model.StorageTarget{Name: "backup", Type: "local_disk", Enabled: true, ConfigCiphertext: "{}"}
	if err := repo.db.Create(target).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Exec("CREATE TRIGGER reject_replacement BEFORE INSERT ON backup_task_storage_targets BEGIN SELECT RAISE(ABORT, 'injected join failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	task.Name = "after"
	task.StorageTargetID = target.ID
	task.StorageTargets = []model.StorageTarget{*target}
	if err := repo.Update(ctx, task); err == nil {
		t.Fatal("expected association error")
	}
	stored, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Name != "before" || stored.StorageTargetID != 1 || len(stored.StorageTargets) != 1 || stored.StorageTargets[0].ID != 1 {
		t.Fatal("task and storage associations were only partially rolled back")
	}
}

func TestSetEnabledRejectsStaleTaskConfig(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := context.Background()
	task := &model.BackupTask{Name: "daily", Type: "file", StorageTargetID: 1, Enabled: true}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	original, err := repo.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := repo.SetEnabled(ctx, task.ID, original.UpdatedAt, false)
	if err != nil || !ok {
		t.Fatalf("disable: %v %v", ok, err)
	}
	changed, err := repo.FindByID(ctx, task.ID)
	if err != nil || changed.Enabled || len(changed.StorageTargets) != 1 {
		t.Fatalf("unexpected state after disable: %v", err)
	}
	changed.CronExpr = "0 5 * * *"
	if err := repo.Update(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.SetEnabled(ctx, task.ID, original.UpdatedAt, true); err != nil || ok {
		t.Fatalf("stale enable: %v %v", ok, err)
	}
	stored, err := repo.FindByID(ctx, task.ID)
	if err != nil || stored.Enabled || stored.CronExpr != changed.CronExpr {
		t.Fatalf("stale toggle modified new config: %v", err)
	}
}

func TestTaskScheduleProjectionAndConditionalUpdate(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := t.Context()
	task := &model.BackupTask{Name: "site", Type: "file", Enabled: true, StorageTargetID: 1, CronExpr: "@daily",
		VerifyEnabled: true, VerifyCronExpr: "@weekly", VerifyMode: "deep", MaintenanceWindows: "time=02:00-04:00",
		Tags: "site", NodePoolTag: "docs", SourcePath: "/private", ExtraConfig: `{"unrelated":true}`, DBPasswordCiphertext: "test",
		LastStatus: "success", RetentionDays: 70, ReplicationTargetIDs: "1"}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	load := func() *model.BackupTask {
		t.Helper()
		stored, err := repo.FindByID(ctx, task.ID)
		if err != nil || stored == nil {
			t.Fatalf("load task: %v", err)
		}
		return stored
	}
	before := load()
	backup, err := repo.FindTaskSchedule(ctx, task.ID, "backup")
	if err != nil || backup == nil || backup.CronExpr != task.CronExpr || backup.MaintenanceWindows != task.MaintenanceWindows ||
		backup.VerifyEnabled || backup.SourcePath != "" || backup.ExtraConfig != "" || backup.DBPasswordCiphertext != "" || len(backup.StorageTargets) != 0 {
		t.Fatalf("backup projection: %+v, %v", backup, err)
	}
	verify, err := repo.FindTaskSchedule(ctx, task.ID, "verify")
	if err != nil || verify == nil || verify.VerifyCronExpr != task.VerifyCronExpr || verify.VerifyMode != task.VerifyMode ||
		verify.CronExpr != "" || verify.SourcePath != "" || verify.ExtraConfig != "" || verify.DBPasswordCiphertext != "" {
		t.Fatalf("verification projection: %+v, %v", verify, err)
	}
	if ok, err := repo.UpdateTaskSchedule(ctx, backup, "backup", "@hourly"); err != nil || !ok {
		t.Fatalf("update backup: %v, %v", ok, err)
	}
	if ok, err := repo.UpdateTaskSchedule(ctx, verify, "verify", "@monthly"); err != nil || ok {
		t.Fatalf("stale verification accepted: %v, %v", ok, err)
	}
	after := load()
	if !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatal("revision did not advance")
	}
	before.CronExpr, before.UpdatedAt = "@hourly", after.UpdatedAt
	if !reflect.DeepEqual(before, after) {
		t.Fatal("updating a schedule changed unrelated task fields or associations")
	}
	verify.UpdatedAt = after.UpdatedAt
	for column, value := range map[string]any{"verify_cron_expr": "@yearly", "verify_enabled": false, "enabled": false} {
		if err := repo.db.Model(task).UpdateColumn(column, value).Error; err != nil {
			t.Fatal(err)
		}
		if ok, err := repo.UpdateTaskSchedule(ctx, verify, "verify", "@monthly"); err != nil || ok {
			t.Fatalf("missed concurrent change to %s: %v, %v", column, ok, err)
		}
		if err := repo.db.Model(task).UpdateColumns(map[string]any{"verify_cron_expr": "@weekly", "verify_enabled": true, "enabled": true}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if ok, err := repo.UpdateTaskSchedule(ctx, verify, "verify", "@monthly"); err != nil || !ok {
		t.Fatalf("update verification: %v, %v", ok, err)
	}
	after = load()
	before.VerifyCronExpr, before.UpdatedAt = "@monthly", after.UpdatedAt
	if !reflect.DeepEqual(before, after) {
		t.Fatal("updating verification changed unrelated task fields or associations")
	}
}

func TestTaskSearchProjectionSkipsConfigurationAndCredentials(t *testing.T) {
	repo := newBackupTaskTestRepository(t)
	ctx := context.Background()
	task := &model.BackupTask{Name: "orders", Type: "mysql", DBName: "daily", DBHost: "db", DBPasswordCiphertext: "unused", StorageTargetID: 1, NodePoolTag: "prod", Tags: "daily", ExtraConfig: "{}"}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	items, err := repo.List(ctx, BackupTaskListOptions{SearchOnly: true})
	if err != nil || len(items) != 1 {
		t.Fatalf("search: %v", err)
	}
	item := items[0]
	if item.ID != task.ID || item.DBName != "daily" || item.NodePoolTag != "prod" || item.Tags != "daily" || item.DBPasswordCiphertext != "" || item.ExtraConfig != "" || item.StorageTarget.ID != 0 || len(item.StorageTargets) > 0 {
		t.Fatal("unexpected search projection")
	}
}

func TestStorageDeletionCannotBeUndoneBySavingTaskAssociations(t *testing.T) {
	ctx := t.Context()
	tasks := newBackupTaskTestRepository(t)
	targets := NewStorageTargetRepository(tasks.db)
	old := &model.StorageTarget{Name: "retired", Type: "local_disk", ConfigCiphertext: "sensitive"}
	if err := targets.Create(ctx, old); err != nil {
		t.Fatal(err)
	}
	if ok, err := targets.DeleteIfUnused(ctx, old.ID, nil); err != nil || !ok {
		t.Fatalf("delete: %v, %v", ok, err)
	}
	task := &model.BackupTask{Name: "new", Type: "file", StorageTargetID: old.ID, StorageTarget: *old, StorageTargets: []model.StorageTarget{*old}}
	if err := tasks.Create(ctx, task); !errors.Is(err, ErrTaskTargetMissing) {
		t.Fatalf("stale task create: %v", err)
	}
	if item, err := targets.FindByID(ctx, old.ID); err != nil || item != nil {
		t.Fatal("resurrected an obsolete target")
	}
	if created, err := tasks.FindByName(ctx, "new"); err != nil || created != nil {
		t.Fatal("failed create was not rolled back")
	}
	task = &model.BackupTask{Name: "current", Type: "file", StorageTargetID: 1}
	if err := tasks.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	task.Name = "edited"
	task.ReplicationTargetIDs = fmt.Sprint(old.ID)
	if err := tasks.Update(ctx, task); !errors.Is(err, ErrTaskTargetMissing) {
		t.Fatalf("stale replica: %v", err)
	}
	task.ReplicationTargetIDs = ""
	task.StorageTargets = []model.StorageTarget{{ID: 1}, *old}
	if err := tasks.Update(ctx, task); !errors.Is(err, ErrTaskTargetMissing) {
		t.Fatalf("stale direct write: %v", err)
	}
	saved, err := tasks.FindByID(ctx, task.ID)
	if err != nil || saved.Name != "current" || saved.ReplicationTargetIDs != "" || len(saved.StorageTargets) != 1 || saved.StorageTargets[0].ID != 1 {
		t.Fatal("failed edit changed task or target assignments")
	}
}
