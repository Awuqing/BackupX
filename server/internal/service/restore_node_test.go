package service

import (
	"errors"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

func TestDatabaseRestoreRechecksNodeBeforeDispatchAndSpec(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := t.Context()
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("task: %v", err)
	}
	owner, err := h.nodes.FindByID(ctx, task.NodeID)
	if err != nil || owner == nil {
		t.Fatalf("owner: %v", err)
	}
	task.Type = "mysql"
	task.DBHost, task.DBName = "fixture.invalid", "db"
	task.DBPasswordCiphertext, err = h.service.cipher.Encrypt([]byte("fixture-password"))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	source := &model.BackupRecord{TaskID: task.ID, NodeID: owner.ID, StorageTargetID: task.StorageTargetID, Status: model.BackupRecordStatusSuccess, FileName: "db.sql", StoragePath: "fixture/db.sql", StartedAt: now, CompletedAt: &now}
	if err := h.records.Create(ctx, source); err != nil {
		t.Fatal(err)
	}
	job, err := h.service.Start(ctx, source.ID, "operator")
	if err != nil {
		t.Fatal(err)
	}
	if spec, err := h.service.GetAgentRestoreSpec(ctx, owner, job.ID); err != nil || spec == nil || spec.DBPassword != "fixture-password" {
		t.Fatalf("allowed: %v", err)
	}
	assertBlocked := func(err error) {
		t.Helper()
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Code != "RESTORE_DATABASE_NODE_CHANGED" {
			t.Fatalf("unexpected result: %v", err)
		}
	}
	task.NodeID = 0
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if detail, err := h.service.Start(ctx, source.ID, "operator"); detail != nil {
		t.Fatal("sent credentials to former owner")
	} else {
		assertBlocked(err)
	}
	if len(h.dispatcher.snapshot()) != 1 {
		t.Fatal("queued a second restore")
	}
	if spec, err := h.service.GetAgentRestoreSpec(ctx, owner, job.ID); spec != nil {
		t.Fatal("former owner received credentials")
	} else {
		assertBlocked(err)
	}
	task.NodePoolTag = "finance"
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if spec, err := h.service.GetAgentRestoreSpec(ctx, owner, job.ID); spec != nil {
		t.Fatal("non-member received credentials")
	} else {
		assertBlocked(err)
	}
	owner.Labels = "db,finance"
	if spec, err := h.service.GetAgentRestoreSpec(ctx, owner, job.ID); err == nil || spec != nil {
		t.Fatal("changed task was supplied to a queued restore after joining the pool")
	}
	if err := h.service.checkDatabaseRestoreNode(ctx, task, source.NodeID, owner); err != nil {
		t.Fatalf("matching pool member: %v", err)
	}
}

func TestDatabaseRestoreResolvesImplicitAndExplicitMaster(t *testing.T) {
	h := newRestoreTestHarness(t, true)
	ctx := t.Context()
	local, err := h.nodes.FindLocal(ctx)
	if err != nil || local == nil {
		t.Fatalf("local node: %v", err)
	}
	task := &model.BackupTask{Type: "postgresql"}
	for _, original := range []uint{0, local.ID} {
		for _, current := range []uint{0, local.ID, local.ID + 1} {
			task.NodeID = current
			err := h.service.checkDatabaseRestoreNode(ctx, task, original, nil)
			if (err == nil) != (current == 0 || current == local.ID) {
				t.Fatalf("original %d current %d: %v", original, current, err)
			}
		}
	}
}
