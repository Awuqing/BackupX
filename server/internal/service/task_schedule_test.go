package service

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestScheduleTriggersUseServerZoneAndKeepSkippedTimes(t *testing.T) {
	zone := time.FixedZone("server", 8*3600)
	now := time.Date(2026, 1, 2, 8, 0, 0, 0, zone)
	triggers, err := scheduleTriggers("CRON_TZ=UTC 0 1,6 * * *", "time=08:00-12:00", now, 5, "备份")
	if err != nil {
		t.Fatal(err)
	}
	if len(triggers) != 5 || triggers[0].At.Hour() != 9 || triggers[0].OutsideWindow || triggers[1].At.Hour() != 14 || !triggers[1].OutsideWindow || triggers[4].At.Day() != 4 {
		t.Fatalf("unexpected triggers: %+v", triggers)
	}
	manual, err := scheduleTriggers("", "", now, 5, "备份")
	if err != nil || manual == nil || len(manual) != 0 {
		t.Fatalf("expected manual schedule: %v %v", manual, err)
	}
}

func TestInvalidSchedulesDoNotChangePersistedOrRegisteredTasks(t *testing.T) {
	ctx := context.Background()
	svc, targets, tasks := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "test"}); err != nil {
		t.Fatal(err)
	}
	scheduler := &backupTaskSchedulerStub{}
	svc.scheduler = scheduler
	input := BackupTaskUpsertInput{Name: "site", Type: "file", SourcePath: "/site", Enabled: true, StorageTargetID: 1, Compression: "gzip"}
	for _, expr := range []string{"61 0 * * *", "0 1 30 2 *", "TZ=UTC", "@every 0s"} {
		input.CronExpr = expr
		if _, err := svc.Create(ctx, input); err == nil {
			t.Fatalf("created task with %s", expr)
		}
	}
	if count, err := tasks.Count(ctx); err != nil || count != 0 || len(scheduler.syncedTasks) != 0 {
		t.Fatalf("invalid schedule stored: %d %v", count, err)
	}
	input.CronExpr = "@every 15m"
	created, err := svc.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.VerifyEnabled = true
	input.VerifyCronExpr = "0 27 * * *"
	if _, err := svc.Update(ctx, created.ID, input); err == nil {
		t.Fatal("invalid verification time accepted")
	}
	stored, err := tasks.FindByID(ctx, created.ID)
	if err != nil || stored == nil || stored.VerifyEnabled || len(scheduler.syncedTasks) != 1 {
		t.Fatalf("invalid edit persisted: %v", err)
	}
	stored.CronExpr = "65 * * * *"
	stored.Enabled = false
	if err := tasks.Update(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Toggle(ctx, created.ID, true); err == nil {
		t.Fatal("reactivated invalid legacy schedule")
	}
	if count, err := tasks.CountEnabled(ctx); err != nil || count != 0 {
		t.Fatalf("invalid toggle persisted: %d %v", count, err)
	}
}
