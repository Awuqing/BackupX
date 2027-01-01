package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
)

type executionOutputProbe struct {
	backup.BackupRunner
	run func(backup.TaskSpec) (*backup.RunResult, error)
}

func (r executionOutputProbe) Run(_ context.Context, spec backup.TaskSpec, _ backup.LogWriter) (*backup.RunResult, error) {
	return r.run(spec)
}

func requireDeliveryError(t *testing.T, err error, code string) {
	t.Helper()
	var app *apperror.AppError
	if !errors.As(err, &app) || app.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestBackupExecutionStagesFailBeforePublishing(t *testing.T) {
	for _, stage := range []string{"runner unavailable", "runner failed", "gzip", "zstd", "encrypt", "stat", "spec", "short upload"} {
		t.Run(stage, func(t *testing.T) {
			ctx := t.Context()
			s, _, tasks, _, records, _, store := newExecutionTestServices(t)
			task, err := tasks.FindByID(ctx, 1)
			if err != nil || task == nil {
				t.Fatalf("task: %v", err)
			}
			task.Compression = "none"
			var artifactDir string
			factory, ok := s.storageRegistry.Factory(storage.TypeLocalDisk)
			if !ok {
				t.Fatal("local disk unavailable")
			}
			probe := &interruptedCopyFactory{ProviderFactory: factory}
			s.storageRegistry.Register(probe)
			s.runnerRegistry = backup.NewRegistry(executionOutputProbe{backup.NewFileRunner(), func(spec backup.TaskSpec) (*backup.RunResult, error) {
				if stage == "runner failed" {
					return nil, errors.New("runner stopped")
				}
				if stage == "spec" {
					t.Fatal("invalid configuration reached runner")
				}
				dir, err := os.MkdirTemp(spec.TempDir, "result-")
				if err != nil {
					return nil, err
				}
				artifactDir = dir
				path := filepath.Join(dir, "backup.tar")
				if stage == "short upload" {
					if err := os.WriteFile(path, []byte("fixture payload"), 0600); err != nil {
						return nil, err
					}
				}
				return &backup.RunResult{TempDir: dir, ArtifactPath: path}, nil
			}})
			switch stage {
			case "runner unavailable":
				s.runnerRegistry = backup.NewRegistry()
			case "spec":
				task.ExcludePatterns = "["
			case "gzip", "zstd":
				task.Compression = stage
			case "encrypt":
				task.Encrypt = true
			case "short upload":
				probe.stage = "short"
			}
			if err := tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			s.SetDependentsResolver(dependentProbe(func(context.Context, uint) ([]uint, error) {
				t.Error("failed run scheduled a dependent")
				return nil, nil
			}))
			s.async = func(job func(context.Context)) bool { job(ctx); return true }
			detail, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || detail == nil || detail.Status != "failed" || detail.ErrorMessage == "" || detail.CompletedAt == nil {
				t.Fatalf("failed stage not finalized: %+v err=%v", detail, err)
			}
			if artifactDir != "" {
				if _, err := os.Stat(artifactDir); !os.IsNotExist(err) {
					t.Fatalf("output directory leaked: %v", err)
				}
			}
			if probe.opened != probe.closed || countFiles(t, store) != 0 || len(s.semaphore) != 0 {
				t.Fatalf("opened=%d closed=%d slots=%d", probe.opened, probe.closed, len(s.semaphore))
			}
			if stage == "short upload" && (probe.uploads != 1 || !strings.Contains(detail.LogContent, "完整性")) {
				t.Fatalf("short write not detected: %s", detail.LogContent)
			}
			saved, err := records.FindByID(ctx, detail.ID)
			if err != nil || saved == nil || saved.Status != "failed" || saved.Checksum != "" || saved.MySQLCheckpoint != "" {
				t.Fatalf("failed backup exposed completed metadata: %+v %v", saved, err)
			}
		})
	}
}

type executionChangingTargetFactory struct {
	storage.ProviderFactory
	afterOpen func()
}

func (f executionChangingTargetFactory) New(ctx context.Context, config map[string]any) (storage.StorageProvider, error) {
	provider, err := f.ProviderFactory.New(ctx, config)
	if err == nil {
		f.afterOpen()
	}
	return provider, err
}

func TestBackupExecutionRepositoryInterruptedWriteCanRetry(t *testing.T) {
	for _, stage := range []string{"disabled", "upload"} {
		t.Run(stage, func(t *testing.T) {
			ctx := t.Context()
			s, _, tasks, targets, _, _, store := newExecutionTestServices(t)
			task, err := tasks.FindByID(ctx, 1)
			if err != nil || task == nil {
				t.Fatalf("task: %v", err)
			}
			task.BackupMode = model.BackupModeRepository
			if err := tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			factory, ok := s.storageRegistry.Factory(storage.TypeLocalDisk)
			if !ok {
				t.Fatal("missing provider")
			}
			probe := &interruptedCopyFactory{ProviderFactory: factory, stage: stage}
			disable := func(enabled bool) {
				dest, err := targets.FindByID(ctx, 1)
				if err != nil || dest == nil {
					t.Fatalf("target: %v", err)
				}
				dest.Enabled = enabled
				if err := targets.Update(ctx, dest); err != nil {
					t.Fatal(err)
				}
			}
			s.storageRegistry.Register(executionChangingTargetFactory{probe, func() {
				if stage == "disabled" {
					disable(false)
				}
			}})
			first, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || first == nil || first.Status != "failed" || first.CompletedAt == nil || probe.opened != 1 || probe.closed != 1 || countFiles(t, store) != 0 {
				t.Fatalf("failed snapshot: %+v opened=%d closed=%d err=%v", first, probe.opened, probe.closed, err)
			}
			if (stage == "disabled" && probe.uploads != 0) || (stage == "upload" && probe.uploads == 0) {
				t.Fatalf("uploads=%d at stage %q", probe.uploads, stage)
			}
			s.storageRegistry.Register(factory)
			disable(true)
			second, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || second == nil || second.Status != "success" || second.BackupKind != model.BackupKindRepository || second.StoragePath == "" {
				t.Fatalf("next snapshot blocked: %+v %v", second, err)
			}
		})
	}
}

type executionRejectBase struct {
	repository.BackupRecordRepository
	err error
}

func (r executionRejectBase) ReserveBase(context.Context, uint, uint, string) (bool, error) {
	return false, r.err
}

func TestBackupExecutionPITRRejectsLostBaseBeforeRunning(t *testing.T) {
	ctx := t.Context()
	s, _, tasks, _, records, _, _ := newExecutionTestServices(t)
	task, err := tasks.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("task: %v", err)
	}
	task.Type = "mysql"
	task.DBHost = "db"
	task.DBName = "*"
	task.DBPort = 3306
	task.Compression = "zstd"
	task.DBPasswordCiphertext, err = s.cipher.Encrypt([]byte("fixture"))
	if err != nil {
		t.Fatal(err)
	}
	task.ExtraConfig = `{"mysqlPitr":true,"fullIntervalHours":24}`
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	runs := 0
	s.runnerRegistry = backup.NewRegistry(executionOutputProbe{backup.NewMySQLRunner(nil), func(spec backup.TaskSpec) (*backup.RunResult, error) {
		runs++
		if spec.Database.Password != "fixture" || !spec.MySQLPITR {
			return nil, errors.New("unexpected database specification")
		}
		at := spec.StartedAt.UTC()
		cp := backup.MySQLCheckpoint{ServerUUID: "fixture", Source: "db:3306", StartFile: "bin.000001", EndFile: "bin.000001", StartPosition: 4, EndPosition: 4, BaselineAt: at, CapturedAt: at, Full: true}
		if spec.MySQLBase != nil {
			cp = *spec.MySQLBase
			cp.Full = false
			cp.EndPosition = 24
			cp.CapturedAt = at
			cp.Files = []string{cp.StartFile}
		}
		dir, err := os.MkdirTemp(spec.TempDir, "pitr-")
		if err != nil {
			return nil, err
		}
		path := filepath.Join(dir, "data.sql")
		if err := os.WriteFile(path, []byte("-- MySQL dump\n"), 0600); err != nil {
			return nil, err
		}
		return &backup.RunResult{ArtifactPath: path, TempDir: dir, MySQLCheckpoint: &cp}, nil
	}})
	full, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || full == nil || full.Status != "success" || full.BackupKind != "full" || !strings.HasSuffix(full.FileName, ".zst") {
		t.Fatalf("full=%+v err=%v", full, err)
	}
	for _, failure := range []error{errors.New("database busy"), nil} {
		s.records = executionRejectBase{records, failure}
		rejected, err := s.RunTaskByIDSync(ctx, 1)
		if err != nil || rejected == nil || rejected.Status != "failed" || rejected.ErrorMessage == "" || runs != 1 {
			t.Fatalf("failed reservation: %+v runs=%d err=%v", rejected, runs, err)
		}
	}
	s.records = records
	next, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || next == nil || next.Status != "success" || next.BackupKind != model.BackupKindBinlog || next.BaseRecordID != full.ID || runs != 2 {
		t.Fatalf("log run=%+v calls=%d err=%v", next, runs, err)
	}
	record, err := records.FindByID(ctx, next.ID)
	if err != nil || record == nil || record.MySQLCheckpoint == "" {
		t.Fatalf("metadata: %v", err)
	}
	provider, err := s.resolveProvider(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.CloseProvider(ctx, provider)
	record.FileName = ""
	path, err := downloadPreparedArtifact(ctx, provider, s.cipher, record, t.TempDir(), backup.NewExecutionLogger(next.ID, nil))
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "-- MySQL dump\n" {
		t.Fatalf("read compressed artifact: %v", err)
	}
	base, err := records.FindByID(ctx, full.ID)
	if err != nil || base == nil {
		t.Fatalf("baseline: %v", err)
	}
	base.MySQLCheckpoint = "incomplete"
	if err := records.Update(ctx, base); err != nil {
		t.Fatal(err)
	}
	rejected, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || rejected == nil || rejected.Status != "failed" || !strings.Contains(rejected.ErrorMessage, "decode MySQL baseline") || runs != 2 {
		t.Fatalf("invalid baseline: %+v err=%v", rejected, err)
	}
}

func TestBackupExecutionRejectsMalformedArtifactsAndTaskSpecs(t *testing.T) {
	s, _, _, _, _, _, _ := newExecutionTestServices(t)
	for _, tc := range []struct {
		task model.BackupTask
		code string
	}{
		{model.BackupTask{SourcePaths: "["}, "BACKUP_TASK_DECODE_FAILED"},
		{model.BackupTask{ExtraConfig: "{"}, "BACKUP_TASK_DECODE_FAILED"},
		{model.BackupTask{DBPasswordCiphertext: "invalid"}, "BACKUP_TASK_DECRYPT_FAILED"},
	} {
		_, err := s.buildTaskSpec(&tc.task, time.Now().UTC())
		requireDeliveryError(t, err, tc.code)
	}
	ctx := t.Context()
	logger := backup.NewExecutionLogger(1, nil)
	provider := &testStorageProvider{objects: map[string][]byte{}}
	record := &model.BackupRecord{ID: 1, StoragePath: "missing.tar"}
	if _, err := downloadPreparedArtifact(ctx, provider, s.cipher, record, filepath.Join(t.TempDir(), "missing"), logger); err == nil || !strings.Contains(err.Error(), "创建恢复子目录失败") {
		t.Fatalf("missing temporary root: %v", err)
	}
	if _, err := downloadPreparedArtifact(ctx, provider, s.cipher, record, t.TempDir(), logger); err == nil || !strings.Contains(err.Error(), "下载备份文件失败") {
		t.Fatalf("missing archive: %v", err)
	}
	for _, key := range []string{"broken.gz", "broken.zst", "broken.enc"} {
		provider.objects[key] = []byte("incomplete")
		record.StoragePath = key
		if _, err := downloadPreparedArtifact(ctx, provider, s.cipher, record, t.TempDir(), logger); err == nil || !strings.Contains(err.Error(), "准备恢复文件失败") {
			t.Fatalf("unexpected %s result: %v", key, err)
		}
	}
}
