package service

import (
	"bytes"
	"context"
	"errors"
	"io"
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

func newRestoreLifecycleRun(t *testing.T, remote bool) (*restoreTestHarness, *model.BackupRecord) {
	t.Helper()
	h := newRestoreTestHarness(t, remote)
	detail, err := h.execution.RunTaskByIDSync(t.Context(), 1)
	if err != nil || detail == nil || detail.Status != "success" {
		t.Fatalf("backup: %+v %v", detail, err)
	}
	r, err := h.records.FindByID(t.Context(), detail.ID)
	if err != nil || r == nil {
		t.Fatalf("read backup: %v", err)
	}
	return h, r
}

func requireRecoveryError(t *testing.T, err error, code string) {
	t.Helper()
	var app *apperror.AppError
	if !errors.As(err, &app) || app.Code != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

type restoreDispatchFunc func(uint, string, any) (uint, error)

func (f restoreDispatchFunc) EnqueueCommand(_ context.Context, id uint, kind string, payload any) (uint, error) {
	return f(id, kind, payload)
}

func TestRestoreDispatchFailuresAndNodeHistory(t *testing.T) {
	h, record := newRestoreLifecycleRun(t, true)
	ctx, s := t.Context(), h.service
	node, err := h.nodes.FindByID(ctx, record.NodeID)
	if err != nil || node == nil || node.IsLocal {
		t.Fatalf("remote node: %v", err)
	}
	_, err = s.StartSelective(ctx, record.ID, []string{"index.html"}, "", "tester")
	requireRecoveryError(t, err, "RESTORE_SELECTIVE_REMOTE_UNSUPPORTED")
	_, err = s.StartSelective(ctx, record.ID, nil, t.TempDir(), "tester")
	requireRecoveryError(t, err, "RESTORE_TARGET_REMOTE_UNSUPPORTED")
	s.dispatcher = nil
	_, err = s.Start(ctx, record.ID, "tester")
	requireRecoveryError(t, err, "RESTORE_DISPATCH_UNAVAILABLE")
	s.dispatcher = h.dispatcher
	node.Status = model.NodeStatusOffline
	if err := h.nodes.UpdateHeartbeat(ctx, node); err != nil {
		t.Fatal(err)
	}
	_, err = s.Start(ctx, record.ID, "tester")
	requireRecoveryError(t, err, "NODE_OFFLINE")
	if len(h.dispatcher.snapshot()) != 0 {
		t.Fatal("sent restore to offline node")
	}
	node.Status = model.NodeStatusOnline
	if err := h.nodes.UpdateHeartbeat(ctx, node); err != nil {
		t.Fatal(err)
	}
	queueFailure := errors.New("offline queue")
	s.dispatcher = restoreDispatchFunc(func(id uint, kind string, _ any) (uint, error) {
		if id != node.ID || kind != model.AgentCommandTypeRestoreRecord {
			t.Fatalf("unexpected dispatch %d %q", id, kind)
		}
		return 0, queueFailure
	})
	_, err = s.Start(ctx, record.ID, "tester")
	requireRecoveryError(t, err, "AGENT_COMMAND_ENQUEUE_FAILED")
	if !errors.Is(err, queueFailure) {
		t.Fatalf("missing dispatch cause: %v", err)
	}
	history, err := s.List(ctx, RestoreRecordListInput{})
	if err != nil || len(history) != 3 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	for _, row := range history {
		if row.Status != "failed" || row.CompletedAt == nil || row.ErrorMessage == "" || row.NodeID != node.ID || row.NodeName != node.Name {
			t.Fatalf("failed recovery did not retain its owner: %+v", row)
		}
	}
	if err := s.finalize(ctx, history[0].ID, "success", ""); err == nil {
		t.Fatal("overwrote a terminal restore")
	}
	s.dispatcher = h.dispatcher
	detail, err := s.Start(ctx, record.ID, "retry")
	if err != nil || detail == nil || detail.Status != "running" {
		t.Fatalf("retry=%+v err=%v", detail, err)
	}
	if err := s.UpdateAgentRestore(ctx, node, detail.ID, AgentRestoreUpdate{Status: "success", LogAppend: "  "}); err != nil {
		t.Fatal(err)
	}
	final, err := s.Get(ctx, detail.ID)
	if err != nil || final == nil || final.Status != "success" || final.CompletedAt == nil || final.LogContent != "" {
		t.Fatalf("completed=%+v err=%v", final, err)
	}
}

func TestRestoreRelayReadsRequestedBaseline(t *testing.T) {
	h, r := newRestoreLifecycleRun(t, true)
	ctx, s := t.Context(), h.service
	node := &model.Node{ID: r.NodeID}
	data, err := os.ReadFile(filepath.Join(h.storageDir, filepath.FromSlash(r.StoragePath)))
	if err != nil {
		t.Fatal(err)
	}
	detail, err := s.Start(ctx, r.ID, "tester")
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []*model.Node{nil, {ID: 99}} {
		_, err := s.DownloadAgentArtifact(ctx, other, detail.ID)
		requireRecoveryError(t, err, "RESTORE_RECORD_FORBIDDEN")
	}
	_, err = s.DownloadAgentArtifact(ctx, node, detail.ID)
	requireRecoveryError(t, err, "AGENT_ARTIFACT_RELAY_UNSUPPORTED")
	r.StorageTransferMode = storage.TransferModeMasterRelay
	r.FileSize = 0
	if err := h.records.Update(ctx, r); err != nil {
		t.Fatal(err)
	}
	diff := &model.BackupRecord{TaskID: r.TaskID, NodeID: r.NodeID, StorageTargetID: r.StorageTargetID, StoragePath: "unused.tar", StorageTransferMode: storage.TransferModeMasterRelay, Status: "success", SourceSnapshot: r.SourceSnapshot, BackupKind: model.BackupKindDifferential, BaseRecordID: r.ID, StartedAt: time.Now().UTC()}
	if err := h.records.Create(ctx, diff); err != nil {
		t.Fatal(err)
	}
	restore := &model.RestoreRecord{TaskID: r.TaskID, NodeID: r.NodeID, BackupRecordID: diff.ID, Status: "running", StartedAt: time.Now().UTC()}
	if err := h.restores.Create(ctx, restore); err != nil {
		t.Fatal(err)
	}
	artifact, err := s.DownloadAgentArtifact(ctx, node, restore.ID, r.ID)
	if err != nil || artifact == nil {
		t.Fatalf("download: %v", err)
	}
	got, readErr := io.ReadAll(artifact.Reader)
	closeErr := artifact.Reader.Close()
	if readErr != nil || closeErr != nil || artifact.Size != -1 || !bytes.Equal(got, data) {
		t.Fatalf("baseline size=%d read=%v close=%v", artifact.Size, readErr, closeErr)
	}
	if _, err := s.DownloadAgentArtifact(ctx, node, restore.ID, diff.ID); err == nil || !strings.Contains(err.Error(), "open master relay artifact") {
		t.Fatalf("expected missing differential: %v", err)
	}
}

type unavailableRestoreTasks struct {
	repository.BackupTaskRepository
	err error
}

func (r unavailableRestoreTasks) FindByID(context.Context, uint) (*model.BackupTask, error) {
	return nil, r.err
}

func TestRestoreQueuedFailuresLeaveDestinationUntouched(t *testing.T) {
	for _, stage := range []string{"cancel", "reload", "runner", "scratch"} {
		t.Run(stage, func(t *testing.T) {
			h, r := newRestoreLifecycleRun(t, false)
			s, ctx := h.service, t.Context()
			dest := filepath.Join(t.TempDir(), "new-directory")
			var queued func(context.Context)
			s.async = func(job func(context.Context)) bool { queued = job; return true }
			detail, err := s.StartSelective(ctx, r.ID, nil, dest, "tester")
			if err != nil || detail == nil || queued == nil {
				t.Fatalf("queue restore: %v", err)
			}
			runCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			switch stage {
			case "cancel":
				for range cap(s.semaphore) {
					s.semaphore <- struct{}{}
				}
				cancel()
			case "reload":
				s.tasks = unavailableRestoreTasks{h.tasks, errors.New("temporary task read failure")}
			case "runner":
				s.runnerRegistry = backup.NewRegistry()
			case "scratch":
				s.tempDir = filepath.Join(t.TempDir(), "occupied")
				if err := os.WriteFile(s.tempDir, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			queued(runCtx)
			final, err := s.Get(ctx, detail.ID)
			if err != nil || final == nil || final.Status != "failed" || final.CompletedAt == nil || final.ErrorMessage == "" {
				t.Fatalf("failed stage %s: %+v %v", stage, final, err)
			}
			if _, err := os.Stat(dest); !os.IsNotExist(err) {
				t.Fatalf("failed stage touched destination: %v", err)
			}
			if stage == "cancel" {
				if len(s.semaphore) != cap(s.semaphore) || !strings.Contains(final.ErrorMessage, "canceled") {
					t.Fatal("canceled work disturbed active slots")
				}
			} else if len(s.semaphore) != 0 {
				t.Fatal("failed restore kept a slot")
			}
		})
	}
}

func TestRestoreHistoryCanceledAndAbsent(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	s, ctx := h.service, t.Context()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := s.ListSources(canceled, 1)
	requireRecoveryError(t, err, "BACKUP_RECORD_GET_FAILED")
	_, err = s.ListSources(ctx, 999)
	requireRecoveryError(t, err, "BACKUP_RECORD_NOT_FOUND")
	_, err = s.List(canceled, RestoreRecordListInput{})
	requireRecoveryError(t, err, "RESTORE_RECORD_LIST_FAILED")
	for _, test := range []struct {
		ctx  context.Context
		code string
	}{{canceled, "RESTORE_RECORD_GET_FAILED"}, {ctx, "RESTORE_RECORD_NOT_FOUND"}} {
		_, err = s.Get(test.ctx, 999)
		requireRecoveryError(t, err, test.code)
		_, _, err = s.SubscribeLogs(test.ctx, 999, 1)
		requireRecoveryError(t, err, test.code)
	}
	node := &model.Node{ID: 2}
	if _, err := s.GetAgentRestoreSpec(canceled, node, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("spec: %v", err)
	}
	if _, err := s.DownloadAgentArtifact(canceled, node, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("artifact: %v", err)
	}
	if err := s.UpdateAgentRestore(canceled, node, 1, AgentRestoreUpdate{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("report: %v", err)
	}
	if err := s.finalize(ctx, 999, "failed", "missing"); err == nil {
		t.Fatal("finalized absent record")
	}
	if err := s.finalize(canceled, 999, "failed", "missing"); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("finalization must check storage after caller cancellation: %v", err)
	}
}

func TestRestoreRejectsBrokenSourcesBeforeScheduling(t *testing.T) {
	h, r := newRestoreLifecycleRun(t, false)
	ctx, s := t.Context(), h.service
	s.async = func(func(context.Context)) bool { t.Fatal("scheduled invalid source"); return false }
	_, err := s.StartSelective(ctx, r.ID, nil, "", "test", "2025-01-01T00:00:00Z")
	requireRecoveryError(t, err, "MYSQL_PITR_TIME_INVALID")
	unavailable := errors.New("read task failed")
	s.tasks = unavailableRestoreTasks{h.tasks, unavailable}
	_, err = s.Start(ctx, r.ID, "test")
	requireRecoveryError(t, err, "BACKUP_TASK_GET_FAILED")
	s.tasks = unavailableRestoreTasks{h.tasks, nil}
	_, err = s.Start(ctx, r.ID, "test")
	requireRecoveryError(t, err, "BACKUP_TASK_NOT_FOUND")
	s.tasks = h.tasks
	r.StorageUploadResults = "invalid"
	if err := h.records.Update(ctx, r); err != nil {
		t.Fatal(err)
	}
	_, err = s.ListSources(ctx, r.ID)
	requireRecoveryError(t, err, "RESTORE_UPLOADS_INVALID")
	_, err = s.selectSource(ctx, []model.BackupRecord{*r}, 1)
	requireRecoveryError(t, err, "RESTORE_UPLOADS_INVALID")
	r.BackupKind = model.BackupKindDifferential
	r.BaseRecordID = 99
	if err := h.records.Update(ctx, r); err != nil {
		t.Fatal(err)
	}
	_, err = s.ListSources(ctx, r.ID)
	requireRecoveryError(t, err, "RESTORE_CHAIN_INVALID")
	_, err = s.Start(ctx, r.ID, "tester")
	requireRecoveryError(t, err, "RESTORE_CHAIN_INVALID")
	if _, err := resolveBackupChain(ctx, r, func(context.Context, uint) (*model.BackupRecord, error) { return nil, unavailable }); !errors.Is(err, unavailable) {
		t.Fatalf("lost lookup failure: %v", err)
	}
	if _, err := s.buildRestoreChain(ctx, &model.BackupRecord{BackupKind: model.BackupKindBinlog}); err == nil {
		t.Fatal("accepted binlog without a baseline")
	}
	paths, err := normalizeRestoreSelection(ctx, []model.BackupRecord{{}}, []string{"legacy.txt"})
	if err != nil || len(paths) != 1 || paths[0] != "legacy.txt" {
		t.Fatalf("legacy selection %v err=%v", paths, err)
	}
	if _, err := normalizeRestoreSelection(ctx, []model.BackupRecord{{Manifest: "invalid"}}, paths); err == nil {
		t.Fatal("accepted invalid manifest")
	}
	if rows, err := s.List(ctx, RestoreRecordListInput{}); err != nil || len(rows) != 0 {
		t.Fatalf("orphan restores: %+v err=%v", rows, err)
	}
}
