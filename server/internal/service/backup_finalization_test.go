package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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
