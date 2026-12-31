package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/backup/retention"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
)

type unavailableTimeoutWrite struct {
	repository.AgentCommandRepository
	id uint
}

func (r unavailableTimeoutWrite) TimeoutActive(ctx context.Context, cmd *model.AgentCommand, threshold time.Time) (bool, error) {
	if cmd.ID == r.id {
		return false, errors.New("transient timeout write failure")
	}
	return r.AgentCommandRepository.TimeoutActive(ctx, cmd, threshold)
}

func TestAgentTimeoutBatchContinuesAfterWriteFailure(t *testing.T) {
	svc, _, records, commands, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	old := queueOldBackup(t, commands, owner)
	other := &model.AgentCommand{NodeID: owner.ID, Type: model.AgentCommandTypeListDir, Status: model.AgentCommandStatusPending, CreatedAt: old.CreatedAt, Payload: `{"path":"/archive"}`}
	if err := commands.Create(ctx, other); err != nil {
		t.Fatal(err)
	}
	exec, _ := hookAgentCompletion(t, svc)
	exec.notifier = unavailableBackupNotifier{}
	threshold := time.Now().UTC().Add(-30 * time.Minute)
	svc.cmdRepo = unavailableTimeoutWrite{commands, old.ID}
	svc.processStaleCommands(ctx, threshold)
	row, err := commands.FindByID(ctx, other.ID)
	if err != nil || row == nil || row.Status != model.AgentCommandStatusTimeout || row.CompletedAt == nil {
		t.Fatalf("second command was not expired: %+v, err=%v", row, err)
	}
	record, err := records.FindByID(ctx, 1)
	if err != nil || record == nil || record.Status != model.BackupRecordStatusRunning || record.CompletedAt != nil {
		t.Fatalf("premature failure despite rejected timeout: %+v, err=%v", record, err)
	}
	svc.cmdRepo = commands
	svc.processStaleCommands(ctx, threshold)
	svc.processStaleCommands(ctx, threshold)
	record, err = records.FindByID(ctx, 1)
	if err != nil || record == nil || record.Status != model.BackupRecordStatusFailed || strings.Count(record.LogContent, "发送备份通知失败") != 1 || strings.Contains(record.LogContent, "private-marker") {
		t.Fatalf("recovery must persist a single sanitized warning: %+v, err=%v", record, err)
	}
}

func TestAgentTimeoutMonitorUsesSupervisorContext(t *testing.T) {
	svc, _, _, commands, owner, _ := newAgentServicePoolTestHarness(t)
	old := queueOldBackup(t, commands, owner)
	runner := &capturingMonitorRunner{}
	svc.SetBackgroundRunner(runner)
	svc.StartCommandTimeoutMonitor(t.Context(), 0, 0)
	if len(runner.tasks) != 1 {
		t.Fatalf("registered %d timeout monitors", len(runner.tasks))
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.tasks[0](stopped)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("monitor ignored supervisor cancellation")
	}
	row, err := commands.FindByID(t.Context(), old.ID)
	if err != nil || row == nil || row.Status != model.AgentCommandStatusPending || row.CompletedAt != nil {
		t.Fatalf("stopped monitor processed command: %+v err=%v", row, err)
	}
}

func TestAgentCommandReadLifecycle(t *testing.T) {
	svc, _, _, commands, owner, other := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	kind := model.AgentCommandTypeListDir
	if id, err := svc.EnqueueCommand(ctx, owner.ID, kind, make(chan int)); id != 0 || err == nil {
		t.Fatal("accepted a payload that cannot be encoded")
	}
	_, err := svc.WaitForCommandResult(ctx, 999, time.Second)
	requireAgentFlowError(t, err, "AGENT_COMMAND_NOT_FOUND")
	err = svc.SubmitCommandResult(ctx, owner, 999, AgentCommandResult{Success: true})
	requireAgentFlowError(t, err, "AGENT_COMMAND_NOT_FOUND")
	for _, status := range []string{model.AgentCommandStatusTimeout, model.AgentCommandStatusCanceled} {
		id, err := svc.EnqueueCommand(ctx, owner.ID, kind, map[string]string{"path": "/archive"})
		if err != nil {
			t.Fatal(err)
		}
		cmd, err := svc.PollCommand(ctx, owner)
		if err != nil || cmd == nil || cmd.ID != id {
			t.Fatalf("claim=%v err=%v", cmd, err)
		}
		err = svc.SubmitCommandResult(ctx, other, id, AgentCommandResult{Success: true})
		requireAgentFlowError(t, err, "AGENT_COMMAND_FORBIDDEN")
		if status == model.AgentCommandStatusTimeout {
			_, err = svc.WaitForCommandResult(ctx, id, time.Nanosecond)
			requireAgentFlowError(t, err, "AGENT_COMMAND_TIMEOUT")
		} else {
			canceled, stop := context.WithCancel(ctx)
			stop()
			if _, err = svc.WaitForCommandResult(canceled, id, 0); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected canceled wait, got %v", err)
			}
		}
		if err := svc.SubmitCommandResult(ctx, owner, id, AgentCommandResult{Success: true, Result: json.RawMessage(`{"entries":[]}`)}); err != nil {
			t.Fatal(err)
		}
		row, err := commands.FindByID(ctx, id)
		if err != nil || row == nil || row.Status != status || row.CompletedAt == nil || row.Payload != "" || row.Result != "" {
			t.Fatalf("late result changed %s command: %+v, %v", status, row, err)
		}
	}
}

func TestAgentRecordReportValidationIsAtomic(t *testing.T) {
	svc, _, records, _, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	record, err := records.FindByID(ctx, 1)
	if err != nil || record == nil {
		t.Fatalf("fixture: %v", err)
	}
	key := backup.BuildRecordStorageKey("file", record.StartedAt, 1, "docs.tar")
	for _, tc := range []struct {
		code   string
		update AgentRecordUpdate
	}{
		{"BACKUP_STORAGE_TARGET_FORBIDDEN", AgentRecordUpdate{StorageTargetID: 99}},
		{"AGENT_STORAGE_TRANSFER_MODE_INVALID", AgentRecordUpdate{StorageTargetID: 1, StorageTransferMode: storage.TransferModeDirect}},
		{"AGENT_STORAGE_TRANSFER_MODE_INVALID", AgentRecordUpdate{StorageTransferMode: storage.TransferModeMasterRelay}},
		{"AGENT_ARTIFACT_INVALID_PATH", AgentRecordUpdate{StoragePath: key}},
		{"AGENT_ARTIFACT_INVALID_PATH", AgentRecordUpdate{StorageTargetID: 1, StoragePath: key, FileName: "wrong.tar"}},
		{"AGENT_ARTIFACT_INVALID", AgentRecordUpdate{FileSize: -1}},
		{"AGENT_ARTIFACT_INVALID", AgentRecordUpdate{Checksum: "abc"}},
		{"AGENT_ARTIFACT_INVALID", AgentRecordUpdate{StorageUploadResults: []StorageUploadResultItem{{StorageTargetID: 1, Status: "pending"}}}},
		{"BACKUP_STORAGE_TARGET_FORBIDDEN", AgentRecordUpdate{StorageUploadResults: []StorageUploadResultItem{{StorageTargetID: 1, Status: "success", StoragePath: key}, {StorageTargetID: 99}}}},
		{"BACKUP_RECORD_STATUS_INVALID", AgentRecordUpdate{Status: "finished"}},
		{"MYSQL_PITR_INVALID", AgentRecordUpdate{MySQLCheckpoint: &backup.MySQLCheckpoint{}}},
	} {
		tc.update.LogAppend = "discarded event"
		err := svc.UpdateRecord(ctx, owner, record.ID, tc.update)
		requireAgentFlowError(t, err, tc.code)
	}
	saved, err := records.FindByID(ctx, record.ID)
	if err != nil || saved == nil || saved.Status != model.BackupRecordStatusRunning || saved.LogContent != "" || saved.FileName != "" || saved.StorageUploadResults != "" || saved.CompletedAt != nil {
		t.Fatalf("rejected updates altered the record: %+v, err=%v", saved, err)
	}
	report := AgentRecordUpdate{
		Status: "success", Checksum: " " + strings.Repeat("AB", 32) + " ", StorageTargetID: 1, FileName: "docs.tar",
		StoragePath: backup.BuildStorageKey("file", record.StartedAt, "docs.tar"), FileSize: 12,
		StorageUploadResults: []StorageUploadResultItem{{StorageTargetID: 1, Status: "success", StoragePath: key, FileSize: 12}},
	}
	if err := svc.UpdateRecord(ctx, owner, record.ID, report); err != nil {
		t.Fatal(err)
	}
	saved, err = records.FindByID(ctx, record.ID)
	if err != nil || saved == nil || saved.StoragePath != key || saved.Checksum != strings.Repeat("ab", 32) || saved.StorageTransferMode != storage.TransferModeMasterRelay || saved.Status != "success" {
		t.Fatalf("completed metadata: %+v, err=%v", saved, err)
	}
	var copies []StorageUploadResultItem
	if err := json.Unmarshal([]byte(saved.StorageUploadResults), &copies); err != nil || len(copies) != 1 || copies[0].TransferMode != storage.TransferModeMasterRelay || copies[0].StoragePath != key {
		t.Fatalf("stored copies: %+v err=%v", copies, err)
	}
}

type unavailableCompletedRecord struct {
	repository.BackupRecordRepository
	err error
}

func (r unavailableCompletedRecord) FindByID(context.Context, uint) (*model.BackupRecord, error) {
	return nil, r.err
}

func TestAgentCompletionReadFailureStillNotifiesOnce(t *testing.T) {
	svc, _, records, _, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	execution, notices := hookAgentCompletion(t, svc)
	queued := 0
	execution.async = func(func(context.Context)) bool { queued++; return false }
	svc.SetBackupSuccessHandler(func(context.Context, *model.BackupTask, *model.BackupRecord) {
		t.Error("cannot replicate without reloading committed object metadata")
	})
	readErr := errors.New("read unavailable")
	svc.recordRepo = unavailableCompletedRecord{records, readErr}
	record, err := records.FindByID(ctx, 1)
	if err != nil || record == nil {
		t.Fatalf("fixture: %v", err)
	}
	key := backup.BuildRecordStorageKey("file", record.StartedAt, 1, "docs.tar")
	update := AgentRecordUpdate{Status: "success", FileName: "docs.tar", StorageTargetID: 1, StoragePath: key, FileSize: 42}
	if err := svc.UpdateRecord(ctx, owner, 1, update); !errors.Is(err, readErr) {
		t.Fatalf("lost read error: %v", err)
	}
	svc.recordRepo = records
	if err := svc.UpdateRecord(ctx, owner, 1, update); err != nil {
		t.Fatal(err)
	}
	if queued != 1 || len(notices.records) != 1 {
		t.Fatalf("queue attempts=%d notices=%d", queued, len(notices.records))
	}
	notice := notices.records[0]
	if notice.ID != 1 || notice.TaskID != 1 || notice.Status != "success" || notice.StoragePath != "" || notice.FileSize != 42 || notice.CompletedAt == nil || !notice.StartedAt.Equal(record.StartedAt) {
		t.Fatalf("fallback notice=%+v", notice)
	}
	saved, err := records.FindByID(ctx, 1)
	if err != nil || saved == nil || saved.Status != "success" || saved.StoragePath != key {
		t.Fatalf("failed to preserve stored object: %+v err=%v", saved, err)
	}
}

func TestAgentRetentionLogHidesProviderDetails(t *testing.T) {
	log := backup.NewExecutionLogger(1, nil)
	logRetention(log, nil, errors.New("private provider detail"))
	logRetention(log, &retention.CleanupResult{Warnings: []string{"private object detail"}}, nil)
	lines := log.String()
	if strings.Contains(lines, "private") || !strings.Contains(lines, "执行保留策略失败") || !strings.Contains(lines, "1 条警告") {
		t.Fatalf("expected both sanitized warnings: %q", lines)
	}
}
