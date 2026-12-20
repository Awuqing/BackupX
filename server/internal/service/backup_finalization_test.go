package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type interruptedFinalization struct {
	repository.BackupRecordRepository
	attempts    int
	lostReply   bool
	unavailable bool
}

func (r *interruptedFinalization) FinalizeRunning(ctx context.Context, item *model.BackupRecord) (bool, error) {
	r.attempts++
	if r.unavailable || (r.attempts == 1 && !r.lostReply) {
		return false, errors.New("test storage unavailable")
	}
	ok, err := r.BackupRecordRepository.FinalizeRunning(ctx, item)
	if ok && err == nil && r.lostReply {
		return false, errors.New("lost acknowledgement")
	}
	return ok, err
}

func TestBackupFinalizationConfirmsWriteBeforeRetry(t *testing.T) {
	for _, lost := range []bool{false, true} {
		name, expected := "temporary failure", 2
		if lost {
			name, expected = "lost acknowledgement", 1
		}
		t.Run(name, func(t *testing.T) {
			s, _, _, _, records, _, _ := newExecutionTestServices(t)
			injected := &interruptedFinalization{BackupRecordRepository: records, lostReply: lost}
			s.records = injected
			record, err := s.RunTaskByIDSync(t.Context(), 1)
			if err != nil || record == nil || record.Status != "success" || injected.attempts != expected {
				t.Fatalf("result: %+v attempts: %d error: %v", record, injected.attempts, err)
			}
			saved, err := records.FindByID(t.Context(), record.ID)
			if err != nil || saved == nil || saved.Manifest == "" || saved.StorageUploadResults == "" || saved.Checksum == "" {
				t.Fatalf("missing recovery metadata: %+v %v", saved, err)
			}
		})
	}
}

func TestBackupFinalizationSurvivesClientDisconnectAndRejectsDuplicates(t *testing.T) {
	s, _, _, _, records, _, _ := newExecutionTestServices(t)
	ctx, cancel := context.WithCancel(t.Context())
	start := time.Now().UTC()
	item := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: start, Status: "running"}
	if err := records.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := s.finalizeRecord(ctx, item.ID, start, model.BackupRecord{Status: "failed", ErrorMessage: "not dispatched"}); err != nil {
		t.Fatal(err)
	}
	if err := s.finalizeRecord(t.Context(), item.ID, start, model.BackupRecord{Status: "success"}); err == nil {
		t.Fatal("second finalization accepted")
	}
	saved, err := records.FindByID(t.Context(), item.ID)
	if err != nil || saved == nil || saved.Status != "failed" || !strings.Contains(saved.ErrorMessage, "not dispatched") {
		t.Fatalf("unexpected saved result %+v %v", saved, err)
	}
}

type brokenCompletionSummary struct {
	repository.BackupTaskRepository
	failures int
}

type countBackupCopies struct{ calls int }

func (p *countBackupCopies) TriggerAutoReplication(context.Context, *model.BackupTask, *model.BackupRecord) {
	p.calls++
}

func TestBackupFinalizationFailurePreservesHistoryAndSuppressesSuccess(t *testing.T) {
	ctx := t.Context()
	s, paths := newDualTargetTask(t)
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first == nil || first.Status != "success" {
		t.Fatalf("first: %+v %v", first, err)
	}
	task, err := s.tasks.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("load task: %v", err)
	}
	task.AlertOnConsecutiveFails = 5
	if err := s.targets.Create(ctx, &model.StorageTarget{Name: "replica", Type: "local_disk", Enabled: true, ConfigCiphertext: "{}"}); err != nil {
		t.Fatal(err)
	}
	task.ReplicationTargetIDs = "3"
	if err := s.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	copies := &countBackupCopies{}
	s.SetReplicationTrigger(copies)
	s.events = NewEventBroadcaster()
	events, stop := s.events.Subscribe(2)
	defer stop()
	notice := &captureBackupResult{}
	s.notifier = notice
	logs, closeLogs := s.logHub.Subscribe(first.ID+1, 128)
	defer closeLogs()
	broken := &interruptedFinalization{BackupRecordRepository: s.records, unavailable: true}
	s.records = broken
	second, err := s.RunTaskByIDSync(ctx, 1)
	var appErr *apperror.AppError
	if second != nil || !errors.As(err, &appErr) || appErr.Code != "BACKUP_RECORD_FINALIZE_FAILED" || broken.attempts != 2 {
		t.Fatalf("second: %+v attempts=%d error=%v", second, broken.attempts, err)
	}
	assertBackupCopies(t, paths, first, true)
	if copies.calls != 0 || len(events) != 0 {
		t.Fatalf("replicas=%d events=%d", copies.calls, len(events))
	}
	if notice.record == nil || notice.record.Status != "failed" || !strings.Contains(notice.record.ErrorMessage, "无法确认") || strings.Contains(notice.record.ErrorMessage, "test storage unavailable") {
		t.Fatalf("unexpected alert: %+v", notice.record)
	}
	lastStatus := ""
	for len(logs) > 0 {
		entry := <-logs
		if entry.Completed {
			lastStatus = entry.Status
		}
	}
	if lastStatus != "failed" {
		t.Fatalf("terminal log status %q", lastStatus)
	}
}

func (r *brokenCompletionSummary) UpdateRunStatus(ctx context.Context, item *model.BackupRecord) error {
	if item.Status != model.BackupRecordStatusRunning && r.failures > 0 {
		r.failures--
		return errors.New("summary test failure")
	}
	return r.BackupTaskRepository.UpdateRunStatus(ctx, item)
}

func TestBackupFinalizationPublishesDurableSuccessDespiteSummaryFailure(t *testing.T) {
	for _, tries := range []int{1, 2} {
		s, _, tasks, _, _, _, _ := newExecutionTestServices(t)
		s.tasks = &brokenCompletionSummary{BackupTaskRepository: tasks, failures: tries}
		s.events = NewEventBroadcaster()
		events, stop := s.events.Subscribe(2)
		t.Cleanup(stop)
		s.async = func(job func(context.Context)) bool { job(t.Context()); return true }
		calls := 0
		s.SetDependentsResolver(dependentProbe(func(context.Context, uint) ([]uint, error) {
			calls++
			return nil, nil
		}))
		record, err := s.RunTaskByIDSync(t.Context(), 1)
		if err != nil || record == nil || record.Status != "success" || calls != 1 || len(events) != 1 || (<-events).Type != model.NotificationEventBackupSuccess {
			t.Fatalf("result: %+v calls=%d %v", record, calls, err)
		}
		if strings.Contains(record.LogContent, "任务摘要或实时通知可能未更新") != (tries == 2) {
			t.Fatalf("unexpected warning after %d failures: %s", tries, record.LogContent)
		}
		task, err := tasks.FindByID(t.Context(), 1)
		if err != nil || task == nil || (tries == 1 && task.LastStatus != "success") {
			t.Fatalf("summary: %+v %v", task, err)
		}
	}
}
