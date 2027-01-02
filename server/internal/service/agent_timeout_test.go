package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func queueOldBackup(t *testing.T, repo repository.AgentCommandRepository, owner *model.Node) *model.AgentCommand {
	t.Helper()
	command := &model.AgentCommand{NodeID: owner.ID, Type: model.AgentCommandTypeRunTask, Status: model.AgentCommandStatusPending, Payload: `{"recordId":1}`, CreatedAt: time.Now().UTC().Add(-time.Hour)}
	if err := repo.Create(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	return command
}

// Put a real PollCommand between the stale scan and its conditional write.
type scanWithPoll struct {
	repository.AgentCommandRepository
	poll func()
}

func (r scanWithPoll) ListStaleActive(ctx context.Context, threshold time.Time) ([]model.AgentCommand, error) {
	list, err := r.AgentCommandRepository.ListStaleActive(ctx, threshold)
	if err == nil && len(list) > 0 {
		r.poll()
	}
	return list, err
}

func TestAgentTimeoutSkipsFreshDispatch(t *testing.T) {
	svc, _, records, commands, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	old := queueOldBackup(t, commands, owner)
	threshold := time.Now().UTC().Add(-30 * time.Minute)
	svc.cmdRepo = scanWithPoll{commands, func() {
		cmd, err := svc.PollCommand(ctx, owner)
		if err != nil || cmd == nil || cmd.ID != old.ID {
			t.Fatalf("poll: %v %v", cmd, err)
		}
		row, err := commands.FindByID(ctx, old.ID)
		if err != nil || row == nil || row.Status != model.AgentCommandStatusDispatched || row.DispatchedAt == nil || !row.DispatchedAt.After(threshold) {
			t.Fatalf("dispatch not established: %v %v", row, err)
		}
	}}
	svc.processStaleCommands(ctx, threshold)
	row, err := commands.FindByID(ctx, old.ID)
	if err != nil || row == nil || row.DispatchedAt == nil {
		t.Fatalf("no dispatched command: %v", err)
	}
	record, err := records.FindByID(ctx, 1)
	if err != nil || record == nil {
		t.Fatal(err)
	}

	if row.Status != model.AgentCommandStatusDispatched || record.Status != model.BackupRecordStatusRunning {
		t.Errorf("newly claimed command and backup should remain dispatched / running")
	}
}

func TestAgentTimeoutChecksNewHeartbeatAtWrite(t *testing.T) {
	svc, db, _, commands, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	past := time.Now().UTC().Add(-time.Hour)
	threshold := past.Add(30 * time.Minute)
	if err := setBackupRecordUpdatedAt(db, 1, past); err != nil {
		t.Fatal(err)
	}
	owner.Status, owner.LastSeen = model.NodeStatusOnline, past
	if err := svc.nodeRepo.UpdateHeartbeat(ctx, owner); err != nil {
		t.Fatal(err)
	}
	cmd := &model.AgentCommand{NodeID: owner.ID, Type: model.AgentCommandTypeRunTask, Status: model.AgentCommandStatusDispatched, Payload: `{"recordId":1}`, CreatedAt: past, DispatchedAt: &past}
	if err := commands.Create(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	rows, err := commands.ListStaleActive(ctx, threshold)
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected one stale command: %v, %v", rows, err)
	}
	owner.LastSeen = time.Now().UTC()
	if err := svc.nodeRepo.UpdateHeartbeat(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if updated, err := commands.TimeoutActive(ctx, &rows[0], threshold); err != nil || updated {
		t.Fatalf("ignored heartbeat after scan: updated=%v err=%v", updated, err)
	}
}

func TestAgentTimeoutReconcilesSummaryWithoutDuplicateCompletion(t *testing.T) {
	svc, _, _, commands, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	old := queueOldBackup(t, commands, owner)
	threshold := time.Now().UTC().Add(-30 * time.Minute)
	_, notices := hookAgentCompletion(t, svc)
	bus := NewEventBroadcaster()
	svc.SetBroadcaster(bus)
	stream, stop := bus.Subscribe(3)
	defer stop()
	tasks := svc.taskRepo
	svc.taskRepo = &failingUpdateTaskRepo{BackupTaskRepository: tasks, err: errors.New("cannot update summary")}
	svc.processStaleCommands(ctx, threshold)
	first, err := commands.FindByID(ctx, old.ID)
	if err != nil || first == nil || !first.TimeoutPending {
		t.Fatalf("expected pending summary update: %v, %v", first, err)
	}
	svc.taskRepo = tasks
	svc.processStaleCommands(ctx, threshold)
	svc.processStaleCommands(ctx, threshold)
	task, err := tasks.FindByID(ctx, 1)
	if err != nil || task == nil || task.LastStatus != model.BackupRecordStatusFailed {
		t.Fatalf("summary was not reconciled: %v, %v", task, err)
	}
	final, err := commands.FindByID(ctx, old.ID)
	if err != nil || final == nil || final.TimeoutPending || len(stream) != 1 || len(notices.records) != 1 {
		t.Fatalf("timeout=%v, err=%v, events=%d, notices=%d", final, err, len(stream), len(notices.records))
	}
}

func TestAgentTimeoutRetriesFailedRecordWrite(t *testing.T) {
	svc, _, records, commands, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	old := queueOldBackup(t, commands, owner)
	threshold := time.Now().UTC().Add(-30 * time.Minute)
	svc.recordRepo = &failingUpdateBackupRecordRepository{BackupRecordRepository: records, updateErr: errors.New("one transient record update failure")}
	svc.processStaleCommands(ctx, threshold)
	pending, err := commands.FindByID(ctx, old.ID)
	if err != nil || pending == nil || !pending.TimeoutPending || pending.Status != model.AgentCommandStatusTimeout {
		t.Fatalf("missing reconciliation: %+v, %v", pending, err)
	}
	svc.recordRepo = records
	for i := 0; i < 3; i++ {
		svc.processStaleCommands(ctx, threshold)
	}
	row, err := commands.FindByID(ctx, old.ID)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	record, err := records.FindByID(ctx, 1)
	if err != nil || record == nil {
		t.Fatal(err)
	}
	task, err := svc.taskRepo.FindByID(ctx, record.TaskID)
	if err != nil || task == nil {
		t.Fatal(err)
	}
	executor := &BackupExecutionService{records: records}
	err = executor.ensureTaskNotRunning(ctx, task)
	if row.TimeoutPending || row.Status != model.AgentCommandStatusTimeout || record.Status != model.BackupRecordStatusFailed || task.LastStatus != model.BackupRecordStatusFailed || err != nil {
		t.Errorf("a recovered database should permit timeout finalization and a new run")
	}
}
