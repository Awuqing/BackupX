package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func newScheduleUpdateFixture(t *testing.T) (*BackupTaskService, *backupTaskSchedulerStub, model.BackupTask) {
	t.Helper()
	svc, targets, tasks := newBackupTaskServiceForTest(t)
	if err := targets.Create(t.Context(), &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "test"}); err != nil {
		t.Fatal(err)
	}
	task := model.BackupTask{Name: "files", Type: "file", StorageTargetID: 1, Enabled: true, CronExpr: "@daily",
		VerifyEnabled: true, VerifyCronExpr: "@every 2h", VerifyMode: "quick", MaintenanceWindows: "time=01:00-04:00"}
	if err := tasks.Create(t.Context(), &task); err != nil {
		t.Fatal(err)
	}
	scheduler := &backupTaskSchedulerStub{}
	svc.SetScheduler(scheduler)
	return svc, scheduler, task
}

type rejectedScheduleWrite struct {
	repository.BackupTaskRepository
	err error
}

func (r rejectedScheduleWrite) UpdateTaskSchedule(context.Context, *model.BackupTask, string, string) (bool, error) {
	return false, r.err
}

func TestTaskScheduleUpdateDoesNotPublishFailedOrUnchangedRules(t *testing.T) {
	svc, scheduler, task := newScheduleUpdateFixture(t)
	ctx := t.Context()
	repo := svc.tasks
	checkError := func(expr, code string) {
		t.Helper()
		_, err := svc.UpdateSchedule(ctx, task.ID, "backup", expr, task.UpdatedAt)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Code != code {
			t.Fatalf("got %v, want %s", err, code)
		}
	}
	release := repo.TryRemove(task.ID)
	if release == nil {
		t.Fatal("failed to acquire deletion lock")
	}
	checkError("@hourly", "BACKUP_TASK_REMOVING")
	release()
	if _, err := svc.UpdateSchedule(ctx, task.ID, "backup", "@daily", task.UpdatedAt.Add(-time.Nanosecond)); err == nil {
		t.Fatal("stale version accepted for unchanged rule")
	}
	scheduler.syncErr = errors.New("runner unavailable")
	result, err := svc.UpdateSchedule(ctx, task.ID, "backup", " @daily ", task.UpdatedAt.UTC())
	if err != nil || result.Changed || result.CronExpr != "@daily" {
		t.Fatalf("unchanged rule: %+v, %v", result, err)
	}
	checkError("@hourly", "BACKUP_TASK_SCHEDULE_FAILED")
	scheduler.syncErr = nil
	svc.tasks = rejectedScheduleWrite{BackupTaskRepository: repo, err: errors.New("database unavailable")}
	checkError("@hourly", "BACKUP_TASK_UPDATE_FAILED")
	svc.tasks = rejectedScheduleWrite{BackupTaskRepository: repo}
	checkError("@hourly", "BACKUP_TASK_CHANGED")
	stored, err := repo.FindByID(ctx, task.ID)
	if err != nil || stored == nil || stored.CronExpr != task.CronExpr || !stored.UpdatedAt.Equal(task.UpdatedAt) ||
		len(scheduler.syncedTasks) != 0 || len(scheduler.removedIDs) != 0 {
		t.Fatalf("unsaved draft changed active configuration: %v, %v", stored, err)
	}
}

func TestTaskScheduleUpdateValidatesOnlySelectedRule(t *testing.T) {
	svc, scheduler, task := newScheduleUpdateFixture(t)
	ctx := t.Context()
	task.MaintenanceWindows = "invalid"
	if err := svc.tasks.Update(ctx, &task); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateSchedule(ctx, task.ID, "backup", "@hourly", task.UpdatedAt); err == nil {
		t.Fatal("accepted a backup with invalid windows")
	}
	result, err := svc.UpdateSchedule(ctx, task.ID, "verify", " TZ=UTC 15 1 * * * ", task.UpdatedAt)
	if err != nil || !result.Changed || len(scheduler.syncedKinds) != 1 || scheduler.syncedKinds[0] != "verify" ||
		scheduler.syncedTasks[0].VerifyCronExpr != "TZ=UTC 15 1 * * *" || scheduler.syncedTasks[0].VerifyMode != task.VerifyMode {
		t.Fatalf("independent verification: %+v, %v", result, err)
	}
	for _, tc := range []struct{ kind, mode, config, code string }{
		{"mysql", "quick", `{"mysqlPitr":true}`, "VERIFY_TYPE_UNSUPPORTED"},
		{"mongodb", "quick", "", "VERIFY_TYPE_UNSUPPORTED"},
		{"mysql", "deep", "", "VERIFY_DEEP_UNSUPPORTED"},
	} {
		task.Type, task.VerifyMode, task.ExtraConfig = tc.kind, tc.mode, tc.config
		if err := svc.tasks.Update(ctx, &task); err != nil {
			t.Fatal(err)
		}
		_, err := svc.UpdateSchedule(ctx, task.ID, "verify", "@daily", task.UpdatedAt)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Code != tc.code {
			t.Fatalf("%s %s: %v, want %s", tc.kind, tc.mode, err, tc.code)
		}
	}
}

func TestTaskScheduleUpdateConcurrentWritersPublishOnlyWinner(t *testing.T) {
	svc, scheduler, task := newScheduleUpdateFixture(t)
	ctx := t.Context()
	type attempt struct {
		expr string
		err  error
	}
	const writers = 8
	start := make(chan struct{})
	results := make(chan attempt, writers)
	for i := range writers {
		go func() {
			expr := fmt.Sprintf("%d 2 * * *", i)
			<-start
			_, err := svc.UpdateSchedule(ctx, task.ID, "backup", expr, task.UpdatedAt)
			results <- attempt{expr, err}
		}()
	}
	close(start)
	var winner string
	for range writers {
		result := <-results
		if result.err == nil {
			if winner != "" {
				t.Fatal("two writers accepted the same revision")
			}
			winner = result.expr
			continue
		}
		var appErr *apperror.AppError
		if !errors.As(result.err, &appErr) || appErr.Code != "BACKUP_TASK_CHANGED" {
			t.Fatalf("unexpected losing result: %v", result.err)
		}
	}
	stored, err := svc.tasks.FindByID(ctx, task.ID)
	if err != nil || stored == nil || winner == "" || stored.CronExpr != winner || stored.VerifyCronExpr != task.VerifyCronExpr ||
		len(scheduler.syncedTasks) != 1 || len(scheduler.syncedKinds) != 1 || scheduler.syncedKinds[0] != "backup" ||
		scheduler.syncedTasks[0].CronExpr != winner || scheduler.syncedTasks[0].MaintenanceWindows != task.MaintenanceWindows {
		t.Fatalf("stored and active task disagree, winner=%q, err=%v", winner, err)
	}
}
