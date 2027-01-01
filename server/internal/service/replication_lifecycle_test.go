package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
)

// 实际读写用例的临时本地存储，只在所选阶段返回错误。
type interruptedCopyFactory struct {
	storage.ProviderFactory
	stage                   string
	source                  string
	opened, closed, uploads int
}

func (f *interruptedCopyFactory) New(ctx context.Context, cfg map[string]any) (storage.StorageProvider, error) {
	source := cfg["basePath"] == f.source
	if (source && f.stage == "open source") || (!source && f.stage == "open destination") {
		return nil, errors.New("storage offline")
	}
	p, err := f.ProviderFactory.New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	f.opened++
	return &interruptedCopyProvider{p, f}, nil
}

type interruptedCopyProvider struct {
	storage.StorageProvider
	factory *interruptedCopyFactory
}

func (p *interruptedCopyProvider) Shutdown(ctx context.Context) error {
	p.factory.closed++
	return storage.CloseProvider(ctx, p.StorageProvider)
}

type interruptedRead struct{ io.ReadCloser }

func (r interruptedRead) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func (p *interruptedCopyProvider) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	if p.factory.stage == "download" {
		return nil, errors.New("archive missing")
	}
	r, err := p.StorageProvider.Download(ctx, key)
	if err == nil && p.factory.stage == "read" {
		return interruptedRead{r}, nil
	}
	return r, err
}

func (p *interruptedCopyProvider) Upload(ctx context.Context, key string, r io.Reader, size int64, metadata map[string]string) error {
	p.factory.uploads++
	switch p.factory.stage {
	case "upload":
		return errors.New("write rejected")
	case "short":
		_, err := io.CopyN(io.Discard, r, 1)
		return err
	}
	return p.StorageProvider.Upload(ctx, key, r, size, metadata)
}

type replicationEventFunc func(string, string, string, map[string]any) error

func (f replicationEventFunc) DispatchEvent(_ context.Context, kind, title, body string, fields map[string]any) error {
	return f(kind, title, body, fields)
}

func TestReplicationFailureCleansScratchAndAllowsRetry(t *testing.T) {
	for _, stage := range []string{"cancel", "scratch", "open source", "download", "read", "open destination", "upload", "short"} {
		t.Run(stage, func(t *testing.T) {
			h := newReplicationTestHarness(t)
			ctx, s := t.Context(), h.repl
			run, err := h.execution.RunTaskByIDSync(ctx, 1)
			if err != nil || run == nil || run.Status != "success" {
				t.Fatalf("backup=%+v err=%v", run, err)
			}
			factory, ok := s.storageRegistry.Factory(storage.TypeLocalDisk)
			if !ok {
				t.Fatal("missing local storage")
			}
			probe := &interruptedCopyFactory{ProviderFactory: factory, stage: stage, source: h.srcDir}
			s.storageRegistry.Register(probe)
			notifications := 0
			s.SetEventDispatcher(replicationEventFunc(func(kind, title, body string, fields map[string]any) error {
				notifications++
				if kind != model.NotificationEventReplicationFailed || fields["backupRecordId"] != run.ID || fields["sourceTargetId"] != uint(1) || fields["destTargetId"] != uint(2) || fields["error"] == "" || title == "" || body == "" {
					t.Errorf("unexpected alert %q %v", kind, fields)
				}
				return errors.New("notification unavailable")
			}))
			tempDir := t.TempDir()
			s.tempDir = tempDir
			jobCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			if stage == "cancel" {
				for range cap(s.semaphore) {
					s.semaphore <- struct{}{}
				}
				cancel()
			}
			if stage == "scratch" {
				s.tempDir = filepath.Join(tempDir, "occupied")
				if err := os.WriteFile(s.tempDir, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.async = func(job func(context.Context)) bool { job(jobCtx); return true }
			queued, err := s.Start(ctx, run.ID, 2, "tester")
			if err != nil || queued == nil {
				t.Fatalf("start: %v", err)
			}
			failed, err := s.Get(ctx, queued.ID)
			if err != nil || failed == nil || failed.Status != "failed" || failed.CompletedAt == nil || failed.ErrorMessage == "" || notifications != 1 {
				t.Fatalf("failed=%+v notifications=%d err=%v", failed, notifications, err)
			}
			if stage == "cancel" {
				if len(s.semaphore) != cap(s.semaphore) || !strings.Contains(failed.ErrorMessage, "canceled") {
					t.Fatal("canceled while queued did not preserve slots")
				}
				for range cap(s.semaphore) {
					<-s.semaphore
				}
			}
			if stage == "short" && !strings.Contains(failed.ErrorMessage, "上传流") {
				t.Fatalf("partial upload: %s", failed.ErrorMessage)
			}
			if probe.opened != probe.closed || countFiles(t, h.destDir) != 0 || len(s.semaphore) != 0 {
				t.Fatalf("opened=%d closed=%d slots=%d", probe.opened, probe.closed, len(s.semaphore))
			}
			if stage == "scratch" {
				if data, err := os.ReadFile(s.tempDir); err != nil || string(data) != "keep" {
					t.Fatal("temporary path damaged")
				}
			} else if entries, err := os.ReadDir(tempDir); err != nil || len(entries) != 0 {
				t.Fatalf("scratch files=%v err=%v", entries, err)
			}
			probe.stage = ""
			s.tempDir = tempDir
			s.async = func(job func(context.Context)) bool { job(ctx); return true }
			retry, err := s.Start(ctx, run.ID, 2, "retry")
			if err != nil || retry == nil || retry.ID == queued.ID {
				t.Fatalf("retry refused: %v", err)
			}
			result, err := s.Get(ctx, retry.ID)
			if err != nil || result == nil || result.Status != "success" || result.FileSize != run.FileSize || result.Checksum != run.Checksum || probe.opened != probe.closed || notifications != 1 {
				t.Fatalf("retry result=%+v opened=%d closed=%d notifications=%d err=%v", result, probe.opened, probe.closed, notifications, err)
			}
		})
	}
}

type rejectedCopyRecord struct {
	repository.ReplicationRecordRepository
}

func (rejectedCopyRecord) Create(context.Context, *model.ReplicationRecord) error {
	return errors.New("replication store unavailable")
}

func TestReplicationPreflightDoesNotReserveFailedDestination(t *testing.T) {
	h := newReplicationTestHarness(t)
	ctx, s := t.Context(), h.repl
	run, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || run == nil || run.Status != "success" {
		t.Fatalf("backup=%+v err=%v", run, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.Start(canceled, run.ID, 2, "tester")
	requireDeliveryError(t, err, "BACKUP_RECORD_GET_FAILED")
	_, err = s.Get(canceled, 1)
	requireDeliveryError(t, err, "REPLICATION_GET_FAILED")
	_, err = s.List(canceled, ReplicationRecordListInput{})
	requireDeliveryError(t, err, "REPLICATION_LIST_FAILED")
	_, err = s.Start(ctx, run.ID, 99, "tester")
	requireDeliveryError(t, err, "REPLICATION_DEST_INVALID")
	dest, err := s.targets.FindByID(ctx, 2)
	if err != nil || dest == nil {
		t.Fatalf("target: %v", err)
	}
	dest.Enabled = false
	if err := s.targets.Update(ctx, dest); err != nil {
		t.Fatal(err)
	}
	_, err = s.Start(ctx, run.ID, 2, "tester")
	requireDeliveryError(t, err, "REPLICATION_DEST_DISABLED")
	dest.Enabled = true
	if err := s.targets.Update(ctx, dest); err != nil {
		t.Fatal(err)
	}
	repo := s.replications
	s.replications = rejectedCopyRecord{repo}
	_, err = s.Start(ctx, run.ID, 2, "tester")
	requireDeliveryError(t, err, "REPLICATION_CREATE_FAILED")
	s.replications = repo
	r, err := h.records.FindByID(ctx, run.ID)
	if err != nil || r == nil {
		t.Fatalf("backup record: %v", err)
	}
	s.async = func(job func(context.Context)) bool { job(ctx); return true }
	s.TriggerAutoReplication(ctx, nil, r)
	s.TriggerAutoReplication(ctx, &model.BackupTask{}, r)
	s.TriggerAutoReplication(ctx, &model.BackupTask{ReplicationTargetIDs: "1,99,2"}, r)
	rows, err := s.List(ctx, ReplicationRecordListInput{})
	if err != nil || len(rows) != 1 || rows[0].Status != "success" || rows[0].DestTargetID != 2 || rows[0].TriggeredBy != "system" {
		t.Fatalf("automatic replication: %+v err=%v", rows, err)
	}
	r.StorageUploadResults = "invalid"
	if err := h.records.Update(ctx, r); err != nil {
		t.Fatal(err)
	}
	_, err = s.Start(ctx, run.ID, 2, "tester")
	requireDeliveryError(t, err, "REPLICATION_SOURCE_INVALID")
}
