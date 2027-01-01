package service

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func taskTransitionFixture(t *testing.T) (*BackupTaskService, BackupTaskUpsertInput) {
	t.Helper()
	svc, targets, _ := newBackupTaskServiceForTest(t, &model.Node{ID: 12, Name: "edge", Token: "test-node"})
	for _, name := range []string{"source", "replica"} {
		if err := targets.Create(t.Context(), &model.StorageTarget{Name: name, Type: "local_disk", Enabled: true, ConfigCiphertext: "fixture", ConfigVersion: 1}); err != nil {
			t.Fatal(err)
		}
	}
	input := DefaultBackupTaskInput()
	input.Name = "original"
	input.Type = "file"
	input.SourcePath = "/source"
	input.Enabled = true
	input.StorageTargetID = 1
	return svc, input
}

func expectTaskFailure(t *testing.T, err error, want string) {
	t.Helper()
	var app *apperror.AppError
	if !errors.As(err, &app) || app.Code != want {
		t.Fatalf("want %s, got %+v", want, app)
	}
}

func TestTaskValidationRejectsIncompatibleTargetsAndModes(t *testing.T) {
	svc, base := taskTransitionFixture(t)
	const invalid = "BACKUP_TASK_INVALID"
	for _, tc := range []struct {
		name, code string
		modify     func(*BackupTaskUpsertInput)
	}{
		{"no name", invalid, func(i *BackupTaskUpsertInput) { i.Name = " " }},
		{"missing storage", "BACKUP_STORAGE_TARGET_INVALID", func(i *BackupTaskUpsertInput) { i.StorageTargetID = 998 }},
		{"missing node", invalid, func(i *BackupTaskUpsertInput) { i.NodeID = 999 }},
		{"pool and fixed node", invalid, func(i *BackupTaskUpsertInput) { i.NodeID = 12; i.NodePoolTag = "pool" }},
		{"differential database", "BACKUP_TASK_DIFF_UNSUPPORTED", func(i *BackupTaskUpsertInput) { i.Type = "sqlite"; i.BackupMode = model.BackupModeDifferential }},
		{"remote differential", "BACKUP_TASK_DIFF_REMOTE_UNSUPPORTED", func(i *BackupTaskUpsertInput) { i.NodeID = 12; i.BackupMode = model.BackupModeDifferential }},
		{"repository database", "BACKUP_TASK_REPOSITORY_UNSUPPORTED", func(i *BackupTaskUpsertInput) { i.Type = "mysql"; i.BackupMode = model.BackupModeRepository }},
		{"repository on pool", "BACKUP_TASK_REPOSITORY_REMOTE_UNSUPPORTED", func(i *BackupTaskUpsertInput) { i.NodePoolTag = "pool"; i.BackupMode = model.BackupModeRepository }},
		{"replicate repository", "BACKUP_TASK_REPOSITORY_REPLICATION_UNSUPPORTED", func(i *BackupTaskUpsertInput) {
			i.ReplicationTargetIDs = []uint{2}
			i.BackupMode = model.BackupModeRepository
		}},
		{"negative retention", invalid, func(i *BackupTaskUpsertInput) { i.RetentionDays = -1 }},
		{"negative copies", invalid, func(i *BackupTaskUpsertInput) { i.MaxBackups = -1 }},
		{"negative weekly retention", invalid, func(i *BackupTaskUpsertInput) { i.KeepWeekly = -1 }},
		{"empty file source", invalid, func(i *BackupTaskUpsertInput) { i.SourcePath = "" }},
		{"missing database host", invalid, func(i *BackupTaskUpsertInput) { i.Type = "mysql" }},
		{"missing database user", invalid, func(i *BackupTaskUpsertInput) { i.Type = "mysql"; i.DBHost = "localhost"; i.DBPort = 3306 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := base
			tc.modify(&input)
			_, err := svc.Create(t.Context(), input)
			expectTaskFailure(t, err, tc.code)
		})
	}
	rows, err := svc.List(t.Context())
	if err != nil || len(rows) != 0 {
		t.Fatalf("invalid draft was saved: %v %v", rows, err)
	}
}

func TestDependentTasksFollowSuccessfulBatchChanges(t *testing.T) {
	ctx := t.Context()
	svc, in := taskTransitionFixture(t)
	create := func(name string, enabled bool, dependencies ...uint) uint {
		t.Helper()
		in.Name = name
		in.Enabled = enabled
		in.DependsOnTaskIDs = dependencies
		in.Tags = "daily,ops"
		task, err := svc.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return task.ID
	}
	root := create("root", true)
	active := create("active", true, root)
	asleep := create("asleep", false, root)
	create("unrelated", true, active)
	tags, err := svc.ListTags(ctx)
	if err != nil || !slices.Contains(tags, "ops") || !slices.Contains(tags, "daily") || len(tags) != 2 {
		t.Fatalf("tags: %v, %v", tags, err)
	}
	check := func(id uint) {
		t.Helper()
		actual, err := svc.TriggerDependents(ctx, root)
		if err != nil || !slices.Equal(actual, []uint{id}) {
			t.Fatalf("dependent tasks: %v %v", actual, err)
		}
	}
	check(active)
	results := svc.BatchToggle(ctx, []uint{0, 999, active}, false)
	if len(results) != 2 || results[0].Success || results[0].Error == "" || !results[1].Success || results[1].Name != "active" {
		t.Fatalf("partial toggle: %+v", results)
	}
	if _, err := svc.Toggle(ctx, asleep, true); err != nil {
		t.Fatal(err)
	}
	check(asleep)
	in.Name = "root"
	in.DependsOnTaskIDs = nil
	_, err = svc.Update(ctx, active, in)
	expectTaskFailure(t, err, "BACKUP_TASK_NAME_EXISTS")
	_, err = svc.Update(ctx, 999, in)
	expectTaskFailure(t, err, "BACKUP_TASK_NOT_FOUND")
	check(asleep)
}

type taskCommitFailure struct {
	repository.BackupTaskRepository
	cause error
}

func (r taskCommitFailure) Create(context.Context, *model.BackupTask) error { return r.cause }
func (r taskCommitFailure) UpdateIfCurrent(context.Context, *model.BackupTask, *time.Time) error {
	return r.cause
}
func (r taskCommitFailure) SetEnabled(context.Context, uint, time.Time, bool) (bool, error) {
	return false, r.cause
}

func TestFailedTaskCommitDoesNotPublishSchedule(t *testing.T) {
	ctx := t.Context()
	svc, in := taskTransitionFixture(t)
	item, err := svc.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	sched := &backupTaskSchedulerStub{}
	svc.SetScheduler(sched)
	underlying := svc.tasks
	in.Name = "revision"
	for _, tc := range []struct {
		err            error
		create, update string
	}{
		{repository.ErrNodeMissing, "BACKUP_NODE_CHANGED", "BACKUP_NODE_CHANGED"},
		{repository.ErrTaskTargetMissing, "BACKUP_STORAGE_TARGET_CHANGED", "BACKUP_STORAGE_TARGET_CHANGED"},
		{errors.New("write failed"), "BACKUP_TASK_CREATE_FAILED", "BACKUP_TASK_UPDATE_FAILED"},
	} {
		svc.tasks = taskCommitFailure{underlying, tc.err}
		_, err = svc.Create(ctx, in)
		expectTaskFailure(t, err, tc.create)
		_, err = svc.Update(ctx, item.ID, in)
		expectTaskFailure(t, err, tc.update)
	}
	_, err = svc.Toggle(ctx, item.ID, false)
	expectTaskFailure(t, err, "BACKUP_TASK_UPDATE_FAILED")
	svc.tasks = taskCommitFailure{underlying, nil}
	_, err = svc.Toggle(ctx, item.ID, false)
	expectTaskFailure(t, err, "BACKUP_TASK_CHANGED")
	saved, err := underlying.FindByID(ctx, item.ID)
	if err != nil || saved == nil || saved.Name != "original" || !saved.Enabled || len(sched.syncedTasks) != 0 {
		t.Fatalf("unexpected state after rejected writes: %v", err)
	}
	svc.tasks = underlying
	sched.syncErr = errors.New("scheduler unavailable")
	_, err = svc.Update(ctx, item.ID, in)
	expectTaskFailure(t, err, "BACKUP_TASK_SCHEDULE_FAILED")
	_, err = svc.Toggle(ctx, item.ID, false)
	expectTaskFailure(t, err, "BACKUP_TASK_SCHEDULE_FAILED")
	if len(sched.syncedTasks) != 2 || sched.syncedTasks[1].Enabled {
		t.Fatal("expected both scheduler sync attempts")
	}
}
