package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"backupx/server/internal/backup/retention"
	"backupx/server/internal/model"
)

func TestAgentManualRemovalWaitsForReceipt(t *testing.T) {
	for _, status := range []string{model.BackupRecordStatusSuccess, model.BackupRecordStatusFailed} {
		t.Run(status, func(t *testing.T) {
			f := prepareRetentionFixture(t)
			ctx := t.Context()
			f.old.Status = status
			retentionCheck(t, f.svc.recordRepo.Update(ctx, f.old))
			request := func() {
				t.Helper()
				exec, _ := hookAgentCompletion(t, f.svc)
				if err := exec.DeleteRecord(ctx, f.old.ID); !errors.Is(err, retention.ErrPending) {
					t.Fatalf("expected pending removal: %v", err)
				}
			}
			request()
			if status == model.BackupRecordStatusFailed {
				_, err := NewBackupRecordService(f.svc.recordRepo, nil, nil).SetLock(ctx, f.old.ID, true)
				retentionConflict(t, err)
			}
			cmd := f.claim(t)
			request()
			extra, err := f.svc.PollCommand(ctx, f.node)
			retentionCheck(t, err)
			if extra != nil {
				t.Fatal("duplicate deletion while the original command is in flight")
			}
			retentionCheck(t, f.svc.SubmitCommandResult(ctx, f.node, cmd.ID, AgentCommandResult{ErrorMessage: "temporary failure"}))
			f.restart()
			f.assertUnavailable(t)
			_, err = os.Stat(filepath.Join(f.base, f.old.StoragePath))
			retentionCheck(t, err)
			request()
			next := f.claim(t)
			if next.ID == cmd.ID {
				t.Fatal("reused failed command")
			}
			f.execute(t, next)
			requireRetentionRecord(t, f.svc, f.old.ID, false)
			_, err = os.Stat(filepath.Join(f.base, f.current.StoragePath))
			retentionCheck(t, err)
		})
	}
}

func TestAgentTaskRemovalKeepsTaskUntilConfirmed(t *testing.T) {
	f := prepareRetentionFixture(t)
	ctx := t.Context()
	exec, _ := hookAgentCompletion(t, f.svc)
	tasks := NewBackupTaskService(f.svc.taskRepo, f.svc.storageRepo, f.svc.cipher)
	tasks.SetExecutionService(exec)
	_, err := tasks.Delete(ctx, f.task.ID)
	retentionConflict(t, err)
	task, err := f.svc.taskRepo.FindByID(ctx, f.task.ID)
	retentionCheck(t, err)
	if task == nil {
		t.Fatal("task removed before agent confirmation")
	}
	requireRetentionRecord(t, f.svc, f.old.ID, true)
	// 列表按 ID 降序；一次请求应派发所有互不依赖的记录。
	old := f.old
	f.old = f.current
	f.execute(t, f.claim(t))
	f.old = old
	f.execute(t, f.claim(t))
	_, err = tasks.Delete(ctx, f.task.ID)
	retentionCheck(t, err)
}

func TestAgentTaskRemovalWaitsForDifferential(t *testing.T) {
	f := prepareRetentionFixture(t)
	ctx := t.Context()
	f.current.BaseRecordID, f.current.BackupKind = f.old.ID, model.BackupKindDifferential
	retentionCheck(t, f.svc.recordRepo.Update(ctx, f.current))
	exec, _ := hookAgentCompletion(t, f.svc)
	tasks := NewBackupTaskService(f.svc.taskRepo, f.svc.storageRepo, f.svc.cipher)
	tasks.SetExecutionService(exec)
	_, err := tasks.Delete(ctx, f.task.ID)
	retentionConflict(t, err)
	child := f.claim(t)
	cmd, err := f.svc.PollCommand(ctx, f.node)
	retentionCheck(t, err)
	if cmd != nil {
		t.Fatal("base deletion dispatched before child confirmation")
	}
	base := f.old
	f.old = f.current
	f.execute(t, child)
	f.old = base
	_, err = tasks.Delete(ctx, f.task.ID)
	retentionConflict(t, err)
	f.execute(t, f.claim(t))
	_, err = tasks.Delete(ctx, f.task.ID)
	retentionCheck(t, err)
}

func TestAgentRetentionResumesAfterTaskDropsTarget(t *testing.T) {
	f, store, api, id, input := mixedRetention(t)
	ctx := t.Context()
	f.execute(t, f.claim(t))
	_, err := api.Update(ctx, id, input)
	retentionCheck(t, err)
	f.task.StorageTargets = f.task.StorageTargets[:1]
	retentionCheck(t, f.svc.taskRepo.Update(ctx, f.task))
	f.task, err = f.svc.taskRepo.FindByID(ctx, f.task.ID)
	retentionCheck(t, err)
	if ids := collectTargetIDs(f.task); len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("updated targets = %v", ids)
	}
	f.current.StorageUploadResults = ""
	retentionCheck(t, f.svc.recordRepo.Update(ctx, f.current))
	f.restart()
	f.rotate(t)
	requireRetentionRecord(t, f.svc, f.old.ID, false)
	if store.objects[f.old.StoragePath] != nil || store.deletes != 2 {
		t.Fatal("original plan was not resumed after the task changed")
	}
	if store.objects[f.current.StoragePath] == nil {
		t.Fatal("removed an unrelated object")
	}
}
