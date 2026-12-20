package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/storage"
)

func newDualTargetTask(t *testing.T) (*BackupExecutionService, []string) {
	t.Helper()
	ctx := context.Background()
	s, _, tasks, targets, _, _, primary := newExecutionTestServices(t)
	second := t.TempDir()
	config, err := s.cipher.EncryptJSON(map[string]any{"basePath": second})
	if err != nil {
		t.Fatal(err)
	}
	target := &model.StorageTarget{Name: "second", Type: storage.TypeLocalDisk, Enabled: true, ConfigCiphertext: config, ConfigVersion: 1}
	if err := targets.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.MaxBackups = 1
	task.StorageTargets = []model.StorageTarget{{ID: task.StorageTargetID}, {ID: target.ID}}
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	return s, []string{primary, second}
}

func assertBackupCopies(t *testing.T, paths []string, record *BackupRecordDetail, present bool) {
	t.Helper()
	for _, dir := range paths {
		path := filepath.Join(dir, filepath.FromSlash(record.StoragePath))
		if present {
			if sum, err := fileSHA256(path); err != nil || sum != record.Checksum {
				t.Fatalf("expected intact copy of #%d at %s: %v", record.ID, path, err)
			}
		} else if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected copy of #%d removed at %s: %v", record.ID, path, err)
		}
	}
}

func TestRetentionPreviewLeavesPolicyAndFilesIntact(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	tasks := NewBackupTaskService(s.tasks, s.targets, s.cipher)
	tasks.SetExecutionService(s)
	task, err := s.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.MaxBackups = 10
	if err := s.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("first backup: %+v, %v", first, err)
	}
	second, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || second.Status != "success" {
		t.Fatalf("second backup: %+v, %v", second, err)
	}
	preview, err := tasks.PreviewRetention(ctx, 1, RetentionPreviewInput{MaxBackups: 1})
	if err != nil || preview.Total != 2 || preview.Candidates != 1 || preview.CandidateSize != first.FileSize || len(preview.OldestIDs) != 1 || preview.OldestIDs[0] != first.ID {
		t.Fatalf("preview: %+v, %v", preview, err)
	}
	if saved, err := s.tasks.FindByID(ctx, 1); err != nil || saved.MaxBackups != 10 {
		t.Fatalf("preview changed the stored policy: %v", err)
	}
	assertBackupCopies(t, paths, first, true)
	assertBackupCopies(t, paths, second, true)
}

func TestRetentionWaitsForDurableSuccessAndCleansAllTargets(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("first backup: %+v, %v", first, err)
	}
	assertBackupCopies(t, paths, first, true)
	records := s.records
	s.records = &backupRecordUpdateObserver{BackupRecordRepository: records, onUpdate: func(record *model.BackupRecord) {
		if record.Status == model.BackupRecordStatusSuccess {
			assertBackupCopies(t, paths, first, true)
		}
	}}
	second, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || second.Status != "success" {
		t.Fatalf("second backup: %+v, %v", second, err)
	}
	assertBackupCopies(t, paths, second, true)
	assertBackupCopies(t, paths, first, false)
	if !strings.Contains(second.LogContent, "保留策略已清理 1 条记录、2 个存储对象") {
		t.Errorf("missing persisted cleanup summary: %s", second.LogContent)
	}
	remaining, err := records.ListSuccessfulByTask(ctx, 1)
	if err != nil || len(remaining) != 1 || remaining[0].ID != second.ID {
		t.Fatalf("unexpected retention result: %+v, %v", remaining, err)
	}
}

type unavailableBackupNotifier struct{}

func (unavailableBackupNotifier) NotifyBackupResult(context.Context, BackupExecutionNotification) error {
	return errors.New("https://example.invalid/webhook?token=private-marker")
}

func TestBackupNotificationWarningPersistsWithoutEndpoint(t *testing.T) {
	s, _ := newDualTargetTask(t)
	s.notifier = unavailableBackupNotifier{}
	record, err := s.RunTaskByIDSync(t.Context(), 1)
	if err != nil || record.Status != "success" {
		t.Fatalf("run: %+v %v", record, err)
	}
	if strings.Count(record.LogContent, "发送备份通知失败") != 1 || strings.Contains(record.LogContent, "private-marker") {
		t.Fatalf("unexpected notification summary: %s", record.LogContent)
	}
}

func TestRetentionPreservesPreviousCopiesOnPartialUpload(t *testing.T) {
	ctx := context.Background()
	s, paths := newDualTargetTask(t)
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("first backup: %+v, %v", first, err)
	}
	target, err := s.targets.FindByID(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	target.QuotaBytes = 1
	if err := s.targets.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
	second, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || second.Status != "success" {
		t.Fatalf("partial backup: %+v, %v", second, err)
	}
	assertBackupCopies(t, paths[:1], second, true)
	assertBackupCopies(t, paths[1:], second, false)
	assertBackupCopies(t, paths, first, true)
	remaining, err := s.records.ListSuccessfulByTask(ctx, 1)
	if err != nil || len(remaining) != 2 {
		t.Fatalf("discarded the last complete backup: %+v, %v", remaining, err)
	}
}
