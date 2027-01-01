package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type verifyFailureEvent func(string, string, string, map[string]any) error

func (f verifyFailureEvent) DispatchEvent(_ context.Context, kind, title, body string, fields map[string]any) error {
	return f(kind, title, body, fields)
}

func TestVerificationSnapshotRoundTripAndMissingSnapshot(t *testing.T) {
	ctx := t.Context()
	h := newVerifyTestHarness(t)
	s := h.verify
	s.async = func(job func(context.Context)) bool { job(ctx); return true }
	s.tempDir = t.TempDir()
	task, err := s.tasks.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("task: %v", err)
	}
	task.BackupMode = model.BackupModeRepository
	if err := s.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	latest, err := s.LatestByTask(ctx, task.ID)
	if err != nil || latest != nil {
		t.Fatalf("unexpected prior check: %+v %v", latest, err)
	}
	run, err := h.execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil || run == nil || run.Status != "success" {
		t.Fatalf("backup: %+v %v", run, err)
	}
	_, err = s.Start(ctx, run.ID, "unsupported", "tester")
	requireRecoveryError(t, err, "VERIFY_MODE_INVALID")
	_, _, err = s.SubscribeLogs(ctx, 99, 2)
	requireRecoveryError(t, err, "VERIFY_RECORD_NOT_FOUND")
	events := 0
	notifier := NewVerificationEventNotifier(verifyFailureEvent(func(kind, title, body string, fields map[string]any) error {
		events++
		if kind != model.NotificationEventVerifyFailed || title == "" || !strings.Contains(body, task.Name) || fields["taskId"] != task.ID || fields["backupRecordId"] != run.ID || fields["error"] == "" {
			t.Errorf("failure event: %q %q %v", kind, body, fields)
		}
		return errors.New("notification unavailable")
	}))
	s.SetNotifier(notifier)
	if err := notifier.NotifyVerificationResult(ctx, task, &model.VerificationRecord{Status: "success"}); err != nil || events != 0 {
		t.Fatal("success sent a failure alert")
	}
	good, err := s.StartByTask(ctx, task.ID, "", "scheduler")
	if err != nil || good == nil || good.Status != "success" || good.BackupRecordID != run.ID || good.Mode != "quick" || !strings.Contains(good.Summary, "CDC") || events != 0 {
		t.Fatalf("verification=%+v err=%v", good, err)
	}
	snapshot := filepath.Join(h.storageDir, filepath.FromSlash(run.StoragePath))
	if err := os.Rename(snapshot, snapshot+".missing"); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"quick", "deep"} {
		bad, err := s.StartByTask(ctx, task.ID, mode, "tester")
		if err != nil || bad == nil || bad.Status != "failed" || bad.ErrorMessage == "" || bad.CompletedAt == nil {
			t.Fatalf("check=%+v err=%v", bad, err)
		}
		latest, err = s.LatestByTask(ctx, task.ID)
		if err != nil || latest == nil || latest.ID != bad.ID || latest.Status != "failed" {
			t.Fatalf("latest=%+v err=%v", latest, err)
		}
		stream, stop, err := s.SubscribeLogs(ctx, bad.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case event, ok := <-stream:
			if !ok || !event.Completed || event.Status != "failed" || event.RecordID != bad.ID {
				t.Errorf("completion=%+v", event)
			}
		default:
			t.Error("missing completion for late subscriber")
		}
		stop()
	}
	if events != 2 {
		t.Fatalf("failure events=%d", events)
	}
	if entries, err := os.ReadDir(s.tempDir); err != nil || len(entries) != 0 {
		t.Fatalf("sandbox leak: %v %v", entries, err)
	}
	exportDir := t.TempDir()
	h.execution.tempDir = exportDir
	_, err = h.execution.DownloadRecord(ctx, run.ID)
	requireRecoveryError(t, err, "BACKUP_RECORD_DOWNLOAD_FAILED")
	if entries, err := os.ReadDir(exportDir); err != nil || len(entries) != 0 {
		t.Fatalf("export leak: %v %v", entries, err)
	}
	h.execution.tempDir = filepath.Join(exportDir, "missing")
	_, err = h.execution.DownloadRecord(ctx, run.ID)
	requireRecoveryError(t, err, "BACKUP_RECORD_DOWNLOAD_FAILED")
}

func TestVerificationCanceledQueriesAndStartupErrors(t *testing.T) {
	h := newVerifyTestHarness(t)
	ctx := t.Context()
	s := h.verify
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := s.StartByTask(canceled, 1, "quick", "test")
	requireRecoveryError(t, err, "BACKUP_RECORD_LIST_FAILED")
	_, err = s.Start(canceled, 1, "quick", "test")
	requireRecoveryError(t, err, "BACKUP_RECORD_GET_FAILED")
	_, err = s.Get(canceled, 1)
	requireRecoveryError(t, err, "VERIFY_RECORD_GET_FAILED")
	_, err = s.LatestByTask(canceled, 1)
	requireRecoveryError(t, err, "VERIFY_RECORD_GET_FAILED")
	_, _, err = s.SubscribeLogs(canceled, 1, 1)
	requireRecoveryError(t, err, "VERIFY_RECORD_GET_FAILED")
	_, err = s.List(canceled, VerificationRecordListInput{})
	requireRecoveryError(t, err, "VERIFY_RECORD_LIST_FAILED")
	if err := s.finalize(ctx, 99, "failed", "test", "", ""); err == nil {
		t.Fatal("finalized unknown verification")
	}
	if err := s.finalize(canceled, 99, "failed", "test", "", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation: %v", err)
	}
	run, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || run == nil || run.Status != "success" {
		t.Fatalf("backup: %+v %v", run, err)
	}
	s.async = func(job func(context.Context)) bool { job(ctx); return true }
	s.tempDir = filepath.Join(t.TempDir(), "occupied")
	if err := os.WriteFile(s.tempDir, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	bad, err := s.Start(ctx, run.ID, "quick", "tester")
	if err != nil || bad == nil || bad.Status != "failed" || bad.CompletedAt == nil || bad.ErrorMessage == "" || len(s.semaphore) != 0 {
		t.Fatalf("failed check: %+v %v", bad, err)
	}
	if data, err := os.ReadFile(s.tempDir); err != nil || string(data) != "keep" {
		t.Fatal("overwrote existing file")
	}
	s.tempDir = t.TempDir()
	registryTargets := s.targets
	s.targets = verificationOfflineTargets{registryTargets}
	for _, mode := range []string{"quick", "deep"} {
		bad, err = s.Start(ctx, run.ID, mode, "test")
		if err != nil || bad == nil || bad.Status != "failed" || bad.ErrorMessage == "" {
			t.Fatalf("missing provider: %+v %v", bad, err)
		}
	}
	s.targets = registryTargets
	ok, err := s.Start(ctx, run.ID, "deep", "tester")
	if err != nil || ok == nil || ok.Status != "success" {
		t.Fatalf("check after retry: %+v %v", ok, err)
	}
}

type verificationOfflineTargets struct {
	repository.StorageTargetRepository
}

func (verificationOfflineTargets) FindByID(context.Context, uint) (*model.StorageTarget, error) {
	return nil, errors.New("provider unavailable")
}

func TestVerificationArtifactTypeChecks(t *testing.T) {
	s := &VerificationService{}
	logger := backup.NewExecutionLogger(1, nil)
	for _, tc := range []struct {
		kind, data string
		pass       bool
	}{
		{"mysql", "-- MySQL dump 10.0\nCREATE TABLE t(i INT);", true},
		{"PostgreSQL", "-- PostgreSQL database dump\n", true},
		{"sqlite", "truncated", false},
		{"saphana", "not a backup", false},
		{"unknown", "", false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "artifact")
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			report, err := s.verifyByType(t.Context(), tc.kind, path, logger)
			if tc.pass && (err != nil || report == nil || report.Detail == "") || !tc.pass && err == nil {
				t.Fatalf("report=%+v err=%v", report, err)
			}
		})
	}
}

func TestVerificationDeepManifestDrift(t *testing.T) {
	h := newVerifyTestHarness(t)
	ctx := t.Context()
	run, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || run == nil || run.Status != "success" {
		t.Fatalf("backup: %+v %v", run, err)
	}
	record, err := h.records.FindByID(ctx, run.ID)
	if err != nil || record == nil {
		t.Fatalf("load record: %v", err)
	}
	logger := backup.NewExecutionLogger(1, nil)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.verify.verifyFiles(canceled, record, t.TempDir(), logger); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check: %v", err)
	}
	for _, raw := range []string{"", "invalid", `{"entries":[{"p":"other","s":1}]}`} {
		record.Manifest = raw
		summary, err := h.verify.verifyFiles(ctx, record, t.TempDir(), logger)
		if raw == "" && (err != nil || !strings.Contains(summary, "清单")) || raw != "" && err == nil {
			t.Fatalf("manifest=%q summary=%q err=%v", raw, summary, err)
		}
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nested", "plain"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	m := backup.Manifest{Entries: []backup.ManifestEntry{{Path: "nested/plain", LinkTarget: "other"}}}
	if err := compareRestoredFiles(ctx, root, m); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("link mismatch: %v", err)
	}
	if err := compareRestoredFiles(canceled, root, m); !errors.Is(err, context.Canceled) {
		t.Fatalf("walk ignored cancellation: %v", err)
	}
}
