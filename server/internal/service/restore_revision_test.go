package service

import (
	"errors"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

func recordedRestoreTask(t *testing.T, h *restoreTestHarness) (*model.BackupTask, *model.BackupRecord) {
	t.Helper()
	task, err := h.tasks.FindByID(t.Context(), 1)
	if err != nil || task == nil {
		t.Fatalf("task: %v", err)
	}
	now := time.Now().UTC()
	source := &model.BackupRecord{TaskID: task.ID, NodeID: task.NodeID, StorageTargetID: task.StorageTargetID, Status: model.BackupRecordStatusSuccess, FileName: "data.tar", StoragePath: "fixture/data.tar", StartedAt: now, CompletedAt: &now}
	if err := h.records.Create(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	return task, source
}

func TestRestoreReviewRejectsStaleTaskBeforeEnqueue(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := t.Context()
	task, record := recordedRestoreTask(t, h)
	stale := task.UpdatedAt.Add(-time.Nanosecond)
	detail, err := h.service.StartWithOptions(ctx, record.ID, "operator", RestoreOptions{ExpectedTaskUpdatedAt: &stale})
	var appErr *apperror.AppError
	if detail != nil || !errors.As(err, &appErr) || appErr.Code != "RESTORE_TASK_CHANGED" {
		t.Fatalf("accepted stale review: %v", err)
	}
	if n, err := h.restores.Count(ctx); err != nil || n != 0 || len(h.dispatcher.snapshot()) != 0 {
		t.Fatalf("stale review created work: %d %v", n, err)
	}
	reviewed := task.UpdatedAt.In(time.FixedZone("UTC+8", 8*3600))
	if err := h.tasks.UpdateRunStatus(ctx, record); err != nil {
		t.Fatal(err)
	}
	detail, err = h.service.StartWithOptions(ctx, record.ID, "operator", RestoreOptions{ExpectedTaskUpdatedAt: &reviewed})
	if err != nil || detail == nil || len(h.dispatcher.snapshot()) != 1 {
		t.Fatalf("unrelated run invalidated the review: %v", err)
	}
}

func TestRestoreReviewRechecksQueuedConfiguration(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := t.Context()
	task, record := recordedRestoreTask(t, h)
	owner, err := h.nodes.FindByID(ctx, task.NodeID)
	if err != nil || owner == nil {
		t.Fatalf("owner: %v", err)
	}
	job, err := h.service.Start(ctx, record.ID, "operator")
	if err != nil {
		t.Fatal(err)
	}
	stored, err := h.restores.FindByID(ctx, job.ID)
	if err != nil || stored.TaskUpdatedAt == nil || !stored.TaskUpdatedAt.Equal(task.UpdatedAt) {
		t.Fatalf("missing task revision: %v", err)
	}
	task.SourcePath = "/changed"
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	spec, err := h.service.GetAgentRestoreSpec(ctx, owner, job.ID)
	var appErr *apperror.AppError
	if spec != nil || !errors.As(err, &appErr) || appErr.Code != "RESTORE_TASK_CHANGED" {
		t.Fatalf("queued restore used new destination: %v", err)
	}
}

func TestRestoreReviewRequiresExplicitHANAConfirmation(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := t.Context()
	task, record := recordedRestoreTask(t, h)
	if detail, err := h.service.StartWithOptions(ctx, record.ID, "operator", RestoreOptions{ConfirmHANAClearLog: true}); detail != nil || err == nil {
		t.Fatal("accepted an unexpected confirmation")
	}
	task.Type = "saphana"
	task.DBName = "FIN"
	task.ExtraConfig = `{"viaSystemDB":true}`
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	task, err := h.tasks.FindByID(ctx, task.ID)
	if err != nil || task == nil {
		t.Fatal(err)
	}
	for _, opt := range []RestoreOptions{{}, {ConfirmHANAClearLog: true}, {ExpectedTaskUpdatedAt: &task.UpdatedAt}} {
		if detail, err := h.service.StartWithOptions(ctx, record.ID, "operator", opt); detail != nil || err == nil {
			t.Fatal("accepted missing review")
		}
	}
	if len(h.dispatcher.snapshot()) != 0 {
		t.Fatal("started without confirmation")
	}
	detail, err := h.service.StartWithOptions(ctx, record.ID, "operator", RestoreOptions{ConfirmHANAClearLog: true, ExpectedTaskUpdatedAt: &task.UpdatedAt})
	if err != nil || detail == nil || !detail.HANAClearLogConfirmed || len(h.dispatcher.snapshot()) != 1 {
		t.Fatalf("confirmed: %+v %v", detail, err)
	}
	owner, err := h.nodes.FindByID(ctx, task.NodeID)
	if err != nil || owner == nil {
		t.Fatal(err)
	}
	if spec, err := h.service.GetAgentRestoreSpec(ctx, owner, detail.ID); err != nil || spec == nil || !spec.HANAClearLogConfirmed {
		t.Fatalf("could not get confirmed restore: %v", err)
	}
	job, err := h.restores.FindByID(ctx, detail.ID)
	if err != nil || job == nil {
		t.Fatal(err)
	}
	job.HANAClearLogConfirmed = false
	if err := h.restores.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	unchanged, err := h.restores.FindByID(ctx, detail.ID)
	if err != nil || unchanged == nil || !unchanged.HANAClearLogConfirmed {
		t.Fatal("status update modified the original confirmation")
	}
	unconfirmed := &model.RestoreRecord{TaskID: task.ID, NodeID: owner.ID, BackupRecordID: record.ID, StartedAt: time.Now(), Status: model.RestoreRecordStatusRunning, TaskUpdatedAt: &task.UpdatedAt}
	if err := h.restores.Create(ctx, unconfirmed); err != nil {
		t.Fatal(err)
	}
	if spec, err := h.service.GetAgentRestoreSpec(ctx, owner, unconfirmed.ID); err == nil || spec != nil {
		t.Fatal("unconfirmed job sent to agent")
	}
}
