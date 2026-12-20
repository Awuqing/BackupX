package service

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func setWriteTargetEnabled(t *testing.T, repo repository.StorageTargetRepository, id uint, enabled bool) {
	t.Helper()
	ctx := context.Background()
	target, err := repo.FindByID(ctx, id)
	if err != nil || target == nil {
		t.Fatalf("lookup storage %d: %v", id, err)
	}
	target.Enabled = enabled
	if err := repo.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
}

func TestStorageUsageSkippedWithoutActiveQuotas(t *testing.T) {
	for _, mode := range []string{"full", model.BackupModeRepository} {
		t.Run(mode, func(t *testing.T) {
			s, paths := newDualTargetTask(t)
			records := &storageUsageCountingRecordRepo{BackupRecordRepository: s.records}
			s.records = records
			ctx := t.Context()
			task, err := s.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			task.BackupMode = mode
			if err := s.tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			result, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || result.Status != "success" || len(result.StorageUploadResults) != len(paths) || records.usageCalls != 0 {
				t.Fatalf("unlimited backup: %+v, %v, queries %d", result, err, records.usageCalls)
			}
		})
	}
}

func TestDisabledStorageSkipsNewUploadsButKeepsExistingBackups(t *testing.T) {
	for _, mode := range []string{"full", model.BackupModeRepository} {
		t.Run(mode, func(t *testing.T) {
			s, paths := newDualTargetTask(t)
			ctx := context.Background()
			task, err := s.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			task.BackupMode = mode
			if err := s.tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			first, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || first.Status != "success" || first.StorageTargetID != 1 {
				t.Fatalf("first backup: %+v, %v", first, err)
			}
			setWriteTargetEnabled(t, s.targets, 1, false)

			second, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || second.Status != "success" || second.StorageTargetID != 2 {
				t.Fatalf("partial backup: %+v, %v", second, err)
			}
			if len(second.StorageUploadResults) != 2 || second.StorageUploadResults[0].Status != "failed" || !strings.Contains(second.StorageUploadResults[0].Error, "停用") {
				t.Fatalf("missing disabled result: %+v", second.StorageUploadResults)
			}
			if _, err := os.Stat(filepath.Join(paths[0], filepath.FromSlash(second.StoragePath))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected file on disabled target: %v", err)
			}
			if _, err := os.Stat(filepath.Join(paths[1], filepath.FromSlash(second.StoragePath))); err != nil {
				t.Fatal(err)
			}
			download, err := s.DownloadRecord(ctx, first.ID)
			if err != nil {
				t.Fatal(err)
			}
			n, copyErr := io.Copy(io.Discard, download.Reader)
			if err := errors.Join(copyErr, download.Reader.Close()); err != nil || n == 0 {
				t.Fatalf("original download: %d bytes, %v", n, err)
			}
		})
	}
}

func TestUploadRetryRequiresSameEnabledDestination(t *testing.T) {
	s, _, _, targets, _, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	target, err := targets.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.waitForUploadRetry(ctx, target, 0); err != nil {
		t.Fatal(err)
	}
	changed := *target
	changed.ConfigCiphertext, err = s.cipher.EncryptJSON(map[string]any{"basePath": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := targets.Update(ctx, &changed); err != nil {
		t.Fatal(err)
	}
	if err := s.waitForUploadRetry(ctx, target, 0); err == nil || !strings.Contains(err.Error(), "配置已变更") {
		t.Fatalf("expected changed configuration, got %v", err)
	}
	setWriteTargetEnabled(t, targets, target.ID, false)
	if err := s.waitForUploadRetry(ctx, &changed, 0); err == nil || !strings.Contains(err.Error(), "停用") {
		t.Fatalf("expected disabled target, got %v", err)
	}
}

func TestAgentDisabledStorageHidesConnectionAndRejectsRelay(t *testing.T) {
	s, _, _, _, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := context.Background()
	setWriteTargetEnabled(t, s.storageRepo, 1, false)
	if spec, err := s.GetTaskSpec(ctx, owner, 1, 1); err == nil || spec != nil || !strings.Contains(err.Error(), "没有启用") {
		t.Fatalf("expected disabled target rejection: %v", err)
	}
	record, err := s.recordRepo.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	key := backup.BuildRecordStorageKey("file", record.StartedAt, record.ID, "artifact.tar")
	input := strings.NewReader("archive")
	if err := s.UploadArtifact(ctx, owner, 1, 1, key, input.Size(), strings.Repeat("0", 64), input); err == nil || !strings.Contains(err.Error(), "已停用") {
		t.Fatalf("expected disabled relay rejection: %v", err)
	}

	if input.Len() != 7 {
		t.Fatal("disabled relay consumed the artifact")
	}
	config, err := s.cipher.EncryptJSON(map[string]any{"basePath": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	second := &model.StorageTarget{Name: "second", Type: "local_disk", Enabled: true, ConfigCiphertext: config}
	if err := s.storageRepo.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	task, err := s.taskRepo.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.StorageTargets = []model.StorageTarget{{ID: 1}, {ID: second.ID}}
	if err := s.taskRepo.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	spec, err := s.GetTaskSpec(ctx, owner, 1, 1)
	if err != nil || len(spec.StorageTargets) != 2 {
		t.Fatalf("mixed targets rejected: %v", err)
	}
	off, on := spec.StorageTargets[0], spec.StorageTargets[1]
	if !off.Disabled || off.ID != 1 || off.Type != "" || off.TransferMode != "" || len(off.Config) != 0 || on.Disabled || on.ID != second.ID || len(on.Config) == 0 {
		t.Fatal("unexpected configuration for enabled and disabled targets")
	}
}

func TestNoWritableTargetsFailsBeforeSourceRead(t *testing.T) {
	s, _, tasks, targets, _, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.SourcePath = filepath.Join(t.TempDir(), "missing")
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	setWriteTargetEnabled(t, targets, 1, false)
	record, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || record.Status != model.BackupRecordStatusFailed || !strings.Contains(record.ErrorMessage, "已停用") || len(record.StorageUploadResults) != 1 {
		t.Fatalf("unexpected failure: %+v, %v", record, err)
	}
}

func TestQueuedBackupPinsAssignmentDuringPacking(t *testing.T) {
	s, _, tasks, targets, _, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	plan, _, err := s.planBackupUploads(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	target, err := targets.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	target.ConfigCiphertext, err = s.cipher.EncryptJSON(map[string]any{"basePath": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := targets.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
	if provider, err := s.uploadProvider(ctx, plan[0], 0, 0, 1); err == nil || provider != nil || !strings.Contains(err.Error(), "配置已变更") {
		t.Fatalf("destination changed after read: %v", err)
	}
	if _, _, err := s.planBackupUploads(ctx, task); err == nil || !strings.Contains(err.Error(), "配置已变更") {
		t.Fatalf("destination changed while queued: %v", err)
	}
}

func setStorageQuota(t *testing.T, repo repository.StorageTargetRepository, id uint, quota int64) {
	t.Helper()
	target, err := repo.FindByID(t.Context(), id)
	if err != nil || target == nil {
		t.Fatalf("target %d: %v", id, err)
	}
	target.QuotaBytes = quota
	if err := repo.Update(t.Context(), target); err != nil {
		t.Fatal(err)
	}
}

func TestStorageQuotaHandlesOverflow(t *testing.T) {
	target := &model.StorageTarget{QuotaBytes: math.MaxInt64}
	if checkStorageQuota(target, math.MaxInt64-2, 3) == nil || checkStorageQuota(target, math.MaxInt64-2, 2) != nil {
		t.Fatal("quota comparison exceeded int64")
	}
}

func TestStorageQuotaIncludesPreviousAdditionalWrites(t *testing.T) {
	for _, mode := range []string{"full", model.BackupModeRepository} {
		t.Run(mode, func(t *testing.T) {
			s, paths := newDualTargetTask(t)
			ctx := t.Context()
			task, err := s.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			task.BackupMode = mode
			if err := s.tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			// 文件内容只有五字节，CDC 块和快照元数据的物理大小与配额无关。
			if mode == model.BackupModeRepository {
				setStorageQuota(t, s.targets, 2, 5)
			}
			first, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || first.Status != "success" || first.FileSize == 0 || len(first.StorageUploadResults) != 2 || first.StorageUploadResults[1].Status != "success" {
				t.Fatalf("first backup: %+v %v", first, err)
			}
			setStorageQuota(t, s.targets, 2, first.FileSize)
			next, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || next.Status != "success" || len(next.StorageUploadResults) != 2 || !strings.Contains(next.StorageUploadResults[1].Error, "配额") {
				t.Fatalf("second backup: %+v %v", next, err)
			}
			if _, err := os.Stat(filepath.Join(paths[1], filepath.FromSlash(next.StoragePath))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected second write: %v", err)
			}
			if _, err := os.Stat(filepath.Join(paths[1], filepath.FromSlash(first.StoragePath))); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAgentRelayQuotaChecksOnlyItsDestinationBeforeReading(t *testing.T) {
	s, _, records, _, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	setStorageQuota(t, s.storageRepo, 1, 10)
	if err := records.Create(ctx, &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", FileSize: 4}); err != nil {
		t.Fatal(err)
	}
	counting := &storageUsageCountingRecordRepo{BackupRecordRepository: records}
	s.recordRepo = counting
	record, err := records.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	key := backup.BuildRecordStorageKey("file", record.StartedAt, record.ID, "artifact.tar")
	input := strings.NewReader("archive")
	err = s.UploadArtifact(ctx, owner, 1, 1, key, input.Size(), strings.Repeat("0", 64), input)
	if err == nil || !strings.Contains(err.Error(), "配额") || input.Len() != 7 || counting.usageCalls != 0 {
		t.Fatalf("relay usage: %v read %d bytes, %d full snapshots", err, 7-input.Len(), counting.usageCalls)
	}
}

func TestAgentDirectStorageQuotasShareSingleSnapshot(t *testing.T) {
	s, _, records, _, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	setStorageQuota(t, s.storageRepo, 1, 100)
	task, err := s.taskRepo.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.StorageTargets = []model.StorageTarget{{ID: 1}}
	for _, limit := range []int64{100, 30, 0} {
		config, err := s.cipher.EncryptJSON(map[string]any{"basePath": t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		target := &model.StorageTarget{Name: t.TempDir(), Type: "local_disk", Enabled: true, ConfigCiphertext: config, QuotaBytes: limit}
		if err := s.storageRepo.Create(ctx, target); err != nil {
			t.Fatal(err)
		}
		task.StorageTargets = append(task.StorageTargets, *target)
	}
	if err := s.taskRepo.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := records.Create(ctx, &model.BackupRecord{TaskID: 1, StorageTargetID: 2, Status: "success", FileSize: 60,
		StorageUploadResults: `[{"storageTargetId":2,"status":"success"},{"storageTargetId":3,"status":"success"}]`}); err != nil {
		t.Fatal(err)
	}
	counting := &storageUsageCountingRecordRepo{BackupRecordRepository: records}
	s.recordRepo = counting
	spec, err := s.GetTaskSpec(ctx, owner, 1, 1)
	if err != nil || len(spec.StorageTargets) != 4 || counting.usageCalls != 1 {
		t.Fatalf("spec: %v, %d queries", err, counting.usageCalls)
	}
	for _, target := range spec.StorageTargets {
		expected, limited := map[uint]int64{2: 40, 3: 0}[target.ID]
		if limited != (target.RemainingBytes != nil) || limited && *target.RemainingBytes != expected {
			t.Fatalf("unexpected allowance on target %d", target.ID)
		}
	}
}

func TestStorageTargetProtectedWhileBackupKeepsItsOriginalPlan(t *testing.T) {
	s, _ := newDualTargetTask(t)
	ctx := t.Context()
	var run func(context.Context)
	s.async = func(job func(context.Context)) bool { run = job; return true }
	first, err := s.RunTaskByID(ctx, 1)
	if err != nil || first.Status != "running" || run == nil {
		t.Fatalf("start: %+v %v", first, err)
	}
	task, err := s.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.StorageTargets = []model.StorageTarget{{ID: 1}}
	if err := s.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	before, err := s.targets.References(ctx, 2)
	if err != nil || before.CanDelete || before.TaskCount != 0 || before.RunningCount != 1 {
		t.Fatalf("active plan: %+v %v", before, err)
	}
	if ok, err := s.targets.DeleteIfUnused(ctx, 2, &before.UpdatedAt); err != nil || ok {
		t.Fatalf("delete active target: %v %v", ok, err)
	}
	run(ctx)
	after, err := s.targets.References(ctx, 2)
	if err != nil || after.CanDelete || after.RunningCount != 0 || after.AdditionalCount != 1 {
		t.Fatalf("retained copy: %+v %v", after, err)
	}
}
