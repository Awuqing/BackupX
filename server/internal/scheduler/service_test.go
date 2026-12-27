package scheduler

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
	servicepkg "backupx/server/internal/service"
)

type fakeTaskRepository struct {
	items []model.BackupTask
}

func (r *fakeTaskRepository) ListSchedulable(context.Context) ([]model.BackupTask, error) {
	return r.items, nil
}
func (r *fakeTaskRepository) ListVerifySchedulable(context.Context) ([]model.BackupTask, error) {
	return nil, nil
}

type fakeRunner struct{ triggered chan uint }

func (r *fakeRunner) RunTaskByID(_ context.Context, id uint) (*servicepkg.BackupRecordDetail, error) {
	select {
	case r.triggered <- id:
	default:
	}
	return nil, nil
}

func TestServiceSyncTaskAndTrigger(t *testing.T) {
	repo := &fakeTaskRepository{}
	runner := &fakeRunner{triggered: make(chan uint, 1)}
	service := NewService(repo, runner, nil)
	if err := service.SyncTask(context.Background(), &model.BackupTask{ID: 1, Enabled: true, CronExpr: "*/1 * * * * *"}); err != nil {
		t.Fatalf("SyncTask returned error: %v", err)
	}
	service.cron.Start()
	defer func() { <-service.cron.Stop().Done() }()
	select {
	case id := <-runner.triggered:
		if id != 1 {
			t.Fatalf("triggered task %d, want 1", id)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("expected scheduled runner to be triggered")
	}
}

func TestServiceSchedulesTasksInLocalTimezone(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("LoadLocation returned error: %v", err)
	}
	originalLocal := time.Local
	time.Local = location
	t.Cleanup(func() {
		time.Local = originalLocal
	})

	service := NewService(&fakeTaskRepository{}, &fakeRunner{}, nil)
	if got := service.cron.Location(); got != location {
		t.Fatalf("cron location = %v, want %v", got, location)
	}

	task := &model.BackupTask{ID: 1, Enabled: true, CronExpr: "0 5 * * *"}
	if err := service.SyncTask(context.Background(), task); err != nil {
		t.Fatalf("SyncTask returned error: %v", err)
	}
	entryID, ok := service.entries[task.ID]
	if !ok {
		t.Fatalf("expected cron entry for task %d", task.ID)
	}

	entry := service.cron.Entry(entryID)
	now := time.Date(2026, 4, 30, 4, 0, 0, 0, location)
	got := entry.Schedule.Next(now)
	want := time.Date(2026, 4, 30, 5, 0, 0, 0, location)
	if !got.Equal(want) {
		t.Fatalf("next run = %s, want %s", got, want)
	}
}

type previewVerifyRunner struct{}

func (previewVerifyRunner) StartByTask(context.Context, uint, string, string) (*servicepkg.VerificationRecordDetail, error) {
	return nil, nil
}

func TestNextTriggersSnapshotsActiveBackupAndVerification(t *testing.T) {
	ctx := context.Background()
	s := NewService(&fakeTaskRepository{}, &fakeRunner{}, nil)
	s.SetVerifyRunner(previewVerifyRunner{})
	for _, task := range []model.BackupTask{
		{ID: 1, Enabled: true, CronExpr: "@every 3h", VerifyEnabled: true, VerifyCronExpr: "@every 4h"},
		{ID: 2, Enabled: true, VerifyEnabled: true, VerifyCronExpr: "@every 2h"},
		{ID: 3, CronExpr: "@hourly"},
	} {
		if err := s.SyncTask(ctx, &task); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.NextTriggers()[1]; !got.Backup.IsZero() || !got.Verify.IsZero() {
		t.Fatal("unstarted schedules must not invent trigger times")
	}
	s.cron.Start()
	defer s.cron.Stop()
	first := s.NextTriggers()
	if len(first) != 2 || first[1].Backup.IsZero() || !first[1].Verify.After(first[1].Backup) || !first[2].Backup.IsZero() || first[2].Verify.IsZero() {
		t.Fatalf("unexpected next runs: %#v", first)
	}
	if err := s.RemoveTask(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if second := s.NextTriggers(); len(second) != 1 || second[2] != first[2] || len(first) != 2 {
		t.Fatalf("unexpected snapshot after removal: %#v", second)
	}
}

func TestPrepareTaskRuleKeepsOtherIntervalAndRejectsInvalidDrafts(t *testing.T) {
	s := NewService(&fakeTaskRepository{}, &fakeRunner{}, nil)
	task := model.BackupTask{ID: 7, Enabled: true, CronExpr: "@every 3h", VerifyEnabled: true, VerifyCronExpr: "@every 4h"}
	if _, err := s.PrepareTaskRule(&task, "verify"); err == nil {
		t.Fatal("preview accepted verification without a runner")
	}
	s.SetVerifyRunner(previewVerifyRunner{})
	if err := s.SyncTask(t.Context(), &task); err != nil {
		t.Fatal(err)
	}
	s.cron.Start()
	defer func() { <-s.cron.Stop().Done() }()
	first := s.NextTriggers()[task.ID]
	backupID, verifyID := s.entries[task.ID], s.verifyEntries[task.ID]
	task.CronExpr = "TZ=UTC"
	if _, err := s.PrepareTaskRule(&task, "backup"); err == nil {
		t.Fatal("invalid backup schedule accepted")
	}
	task.CronExpr = "@every 5h"
	applyBackup, err := s.PrepareTaskRule(&task, "backup")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.NextTriggers()[task.ID]; got != first || got.Backup.IsZero() || got.Verify.IsZero() {
		t.Fatalf("preparation affected live schedules: %+v", got)
	}
	applyBackup()
	second := s.NextTriggers()[task.ID]
	if s.entries[task.ID] == backupID || s.verifyEntries[task.ID] != verifyID || !second.Backup.After(first.Backup) || second.Verify != first.Verify {
		t.Fatalf("backup change: %+v -> %+v", first, second)
	}
	backupID = s.entries[task.ID]
	task.VerifyCronExpr = "@every 6h"
	applyVerify, err := s.PrepareTaskRule(&task, "verify")
	if err != nil {
		t.Fatal(err)
	}
	applyVerify()
	third := s.NextTriggers()[task.ID]
	if s.entries[task.ID] != backupID || s.verifyEntries[task.ID] == verifyID || third.Backup != second.Backup ||
		!third.Verify.After(second.Verify) || len(s.cron.Entries()) != 2 {
		t.Fatalf("verification change: %+v -> %+v", second, third)
	}
}
