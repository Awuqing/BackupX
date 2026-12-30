package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

func TestBackupExecutionServiceChecksMaintenanceWindowInLocalTime(t *testing.T) {
	originalLocal := time.Local
	time.Local = time.FixedZone("Asia/Shanghai", 8*3600)
	defer func() {
		time.Local = originalLocal
	}()

	// 2026-04-20 18:30:00 UTC == 2026-04-21 02:30:00+08:00 (Tuesday in Master local time, Monday in UTC).
	fixedUTC := time.Date(2026, 4, 20, 18, 30, 0, 0, time.UTC)

	t.Run("allows run inside Master local maintenance window", func(t *testing.T) {
		execution, _, tasks, _, _, _, _ := newExecutionTestServices(t)
		execution.now = func() time.Time { return fixedUTC }

		ctx := context.Background()
		task, err := tasks.FindByID(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		task.RetentionDays = 0
		task.MaintenanceWindows = "days=tue,time=02:00-04:00"
		if err := tasks.Update(ctx, task); err != nil {
			t.Fatal(err)
		}

		record, err := execution.RunTaskByIDSync(ctx, task.ID)
		if err != nil {
			t.Fatalf("expected run inside Master local window to succeed, got error: %v", err)
		}
		if record.Status != model.BackupRecordStatusSuccess {
			t.Fatalf("expected success status, got %q", record.Status)
		}
	})

	t.Run("rejects run matching only UTC window outside Master local window", func(t *testing.T) {
		execution, _, tasks, _, _, _, _ := newExecutionTestServices(t)
		execution.now = func() time.Time { return fixedUTC }

		ctx := context.Background()
		task, err := tasks.FindByID(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		task.RetentionDays = 0
		// Matches UTC (Mon 18:30) but NOT Master local time (Tue 02:30).
		task.MaintenanceWindows = "days=mon,time=18:00-19:00"
		if err := tasks.Update(ctx, task); err != nil {
			t.Fatal(err)
		}

		_, err = execution.RunTaskByIDSync(ctx, task.ID)
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Code != "BACKUP_TASK_OUTSIDE_WINDOW" {
			t.Fatalf("expected BACKUP_TASK_OUTSIDE_WINDOW, got: %v", err)
		}
	})
}

func TestDifferentialBackupWorksWhenBoundToLocalMasterNode(t *testing.T) {
	localNode := &model.Node{Name: "master-local", Token: "tok-master-local", IsLocal: true, Status: model.NodeStatusOnline}
	remoteNode := &model.Node{Name: "edge-remote", Token: "tok-edge-remote", IsLocal: false, Status: model.NodeStatusOnline}
	execution, _, tasks, _, _, sourceDir, _ := newExecutionTestServices(t, localNode, remoteNode)
	execution.SetClusterDependencies(&nodeRepoStub{nodes: []model.Node{*localNode, *remoteNode}}, nil)

	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	execution.now = func() time.Time { return now }

	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.NodeID = localNode.ID
	task.BackupMode = model.BackupModeDifferential
	task.DiffFullIntervalDays = 7
	task.RetentionDays = 0
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}

	full, err := execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil || full.Status != model.BackupRecordStatusSuccess || full.BackupKind != model.BackupKindFull {
		t.Fatalf("first run should create full baseline: record=%+v err=%v", full, err)
	}
	if full.NodeID != localNode.ID {
		t.Fatalf("expected record NodeID=%d, got %d", localNode.ID, full.NodeID)
	}

	if err := os.WriteFile(filepath.Join(sourceDir, "added.txt"), []byte("delta"), 0o644); err != nil {
		t.Fatal(err)
	}
	now = now.Add(24 * time.Hour)
	diff, err := execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	if diff.Status != model.BackupRecordStatusSuccess || diff.BackupKind != model.BackupKindDifferential || diff.BaseRecordID != full.ID {
		t.Fatalf("expected differential backup referencing full #%d on local node #%d, got kind=%q base=%d status=%q",
			full.ID, localNode.ID, diff.BackupKind, diff.BaseRecordID, diff.Status)
	}

	// Advancing past DiffFullIntervalDays via injectable s.now must start a new full baseline.
	now = now.Add(8 * 24 * time.Hour)
	nextFull, err := execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatalf("expired-baseline run failed: %v", err)
	}
	if nextFull.BackupKind != model.BackupKindFull || nextFull.BaseRecordID != 0 {
		t.Fatalf("expected new full baseline after interval expiry, got kind=%q base=%d", nextFull.BackupKind, nextFull.BaseRecordID)
	}

	// Remote node IDs must never resolve a differential baseline locally.
	remoteTask := *task
	remoteTask.NodeID = remoteNode.ID
	if _, _, ok := execution.resolveDifferentialBase(ctx, &remoteTask, nil); ok {
		t.Fatal("resolveDifferentialBase must reject non-local remote node IDs")
	}
}
