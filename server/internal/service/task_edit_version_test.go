package service

import (
	"context"
	"errors"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type taskEditInterleavingRepository struct {
	repository.BackupTaskRepository
	beforeSave func()
}

func (r taskEditInterleavingRepository) FindByName(ctx context.Context, name string) (*model.BackupTask, error) {
	r.beforeSave()
	return r.BackupTaskRepository.FindByName(ctx, name)
}

func TestTaskEditRejectsScheduleChangeDuringValidation(t *testing.T) {
	svc, scheduler, task := newScheduleUpdateFixture(t)
	ctx := t.Context()
	target := &model.StorageTarget{Name: "second", Type: "local_disk", Enabled: true, ConfigCiphertext: "test"}
	if err := svc.targets.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	// 在完整编辑读取旧版本后、写入事务前，由日历保存新的规则。
	svc.tasks = taskEditInterleavingRepository{BackupTaskRepository: svc.tasks, beforeSave: func() {
		if _, err := svc.UpdateSchedule(ctx, task.ID, "backup", "0 3 * * *", task.UpdatedAt); err != nil {
			t.Fatal(err)
		}
	}}
	input := BackupTaskUpsertInput{
		Name: "changed", Type: task.Type, Enabled: true, SourcePath: "/new", CronExpr: task.CronExpr,
		StorageTargetIDs: []uint{target.ID},
	}
	_, err := svc.Update(ctx, task.ID, input)
	var conflict *apperror.AppError
	if !errors.As(err, &conflict) || conflict.Status != 409 || conflict.Code != "BACKUP_TASK_CHANGED" {
		t.Fatalf("expected edit conflict, got %v", err)
	}
	// 旧页面再次保存时，应在校验阶段之前直接拒绝。
	_, err = svc.UpdateIfUnchanged(ctx, task.ID, input, &task.UpdatedAt)
	if !errors.As(err, &conflict) || conflict.Status != 409 || conflict.Code != "BACKUP_TASK_CHANGED" {
		t.Fatalf("expected stale page conflict, got %v", err)
	}
	stored, err := svc.tasks.FindByID(ctx, task.ID)
	if err != nil || stored == nil || stored.CronExpr != "0 3 * * *" || stored.VerifyCronExpr != task.VerifyCronExpr ||
		stored.Name != task.Name || stored.SourcePath != task.SourcePath || stored.StorageTargetID != task.StorageTargetID ||
		len(stored.StorageTargets) != 1 || stored.StorageTargets[0].ID != task.StorageTargetID {
		t.Fatalf("stale edit changed configuration or targets: %+v, %v", stored, err)
	}
	if len(scheduler.syncedTasks) != 1 || scheduler.syncedTasks[0].CronExpr != stored.CronExpr || len(scheduler.removedIDs) != 0 {
		t.Fatalf("stale edit touched scheduler: %+v", scheduler)
	}
}
