package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/backup/retention"
	"backupx/server/internal/metrics"
	"backupx/server/internal/model"
	"backupx/server/internal/storage"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

type agentNotices struct{ records []*model.BackupRecord }

func (n *agentNotices) NotifyBackupResult(_ context.Context, e BackupExecutionNotification) error {
	n.records = append(n.records, e.Record)
	return nil
}

func hookAgentCompletion(t *testing.T, svc *AgentService) (*BackupExecutionService, *agentNotices) {
	t.Helper()
	n := &agentNotices{}
	execution := NewBackupExecutionService(svc.taskRepo, svc.recordRepo, svc.storageRepo, svc.registry, nil, nil, retention.NewService(svc.recordRepo, svc.cipher.Key()), svc.cipher, n, t.TempDir(), 1, 0, "")
	execution.async = func(job func(context.Context)) bool { job(t.Context()); return true }
	execution.SetMetrics(metrics.New("test"))
	execution.SetClusterDependencies(svc.nodeRepo, svc)
	svc.SetBackupCompletionHandler(execution.AfterAgentBackup)
	svc.SetBackupSuccessHandler(execution.AfterBackupSuccess)
	return execution, n
}

func TestAgentCompletionObservesEachTerminalTransitionOnce(t *testing.T) {
	for _, kind := range []string{"success", "failed", "timeout", "threshold"} {
		t.Run(kind, func(t *testing.T) {
			svc, _, records, commands, owner, _ := newAgentServicePoolTestHarness(t)
			ctx := t.Context()
			execution, notices := hookAgentCompletion(t, svc)
			bus := NewEventBroadcaster()
			svc.SetBroadcaster(bus)
			stream, stop := bus.Subscribe(3)
			defer stop()
			status := model.BackupRecordStatusFailed
			switch kind {
			case "success":
				status = model.BackupRecordStatusSuccess
			case "timeout":
				queueOldBackup(t, commands, owner)
			case "threshold":
				task, err := svc.taskRepo.FindByID(ctx, 1)
				if err != nil {
					t.Fatal(err)
				}
				task.AlertOnConsecutiveFails = 2
				if err := svc.taskRepo.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if kind == "timeout" {
					svc.processStaleCommands(ctx, time.Now().UTC().Add(-30*time.Minute))
				} else if err := svc.UpdateRecord(ctx, owner, 1, AgentRecordUpdate{Status: status, FileSize: 123}); err != nil {
					t.Fatal(err)
				}
			}
			saved, err := records.FindByID(ctx, 1)
			if err != nil || saved == nil || saved.Status != status || len(stream) != 1 {
				t.Fatalf("status=%s events=%d err=%v", status, len(stream), err)
			}
			if got := testutil.ToFloat64(execution.metrics.TaskRunTotal.WithLabelValues(status, "file")); got != 1 {
				t.Fatalf("runs=%v", got)
			}
			if kind == "success" {
				if got := testutil.ToFloat64(execution.metrics.TaskBytesTotal.WithLabelValues("file")); got != 123 {
					t.Fatalf("bytes=%v", got)
				}
			}
			if kind == "threshold" {
				if len(notices.records) != 0 {
					t.Fatal("ignored notification threshold")
				}
			} else if len(notices.records) != 1 || notices.records[0].Status != status || notices.records[0].CompletedAt == nil || !notices.records[0].CompletedAt.Equal(*saved.CompletedAt) {
				t.Fatalf("unexpected notices %+v", notices.records)
			}
		})
	}
}

func TestAgentRetentionUsesOriginalStorageOwner(t *testing.T) {
	for _, kind := range []string{"relay", "direct", "partial", "locked"} {
		t.Run(kind, func(t *testing.T) {
			svc, _, records, _, owner, _ := newAgentServicePoolTestHarness(t)
			ctx := t.Context()
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			task, err := svc.taskRepo.FindByID(ctx, 1)
			check(err)
			task.MaxBackups = 1
			check(svc.taskRepo.Update(ctx, task))
			target, err := svc.storageRepo.FindByID(ctx, 1)
			check(err)
			cfg := map[string]any{}
			check(svc.cipher.DecryptJSON(target.ConfigCiphertext, &cfg))
			execution, notices := hookAgentCompletion(t, svc)
			dispatch := &fakeDispatcher{}
			execution.SetClusterDependencies(svc.nodeRepo, dispatch)
			first, err := records.FindByID(ctx, 1)
			check(err)
			mode := storage.TransferModeMasterRelay
			if kind == "direct" {
				mode = storage.TransferModeDirect
				cfg["masterRelay"] = false
				target.ConfigCiphertext, err = svc.cipher.EncryptJSON(cfg)
				check(err)
				check(svc.storageRepo.Update(ctx, target))
			}
			var firstKey string
			for i := range 2 {
				record := first
				if i == 1 {
					record = &model.BackupRecord{TaskID: task.ID, StorageTargetID: target.ID, NodeID: owner.ID, Status: model.BackupRecordStatusRunning, StartedAt: time.Now().UTC()}
					if kind == "partial" {
						record.PlannedTargetIDs = "1,2"
					}
					check(records.Create(ctx, record))
				}
				data := []byte(fmt.Sprintf("artifact-%d", i))
				key := backup.BuildRecordStorageKey(task.Type, record.StartedAt, record.ID, "archive.tar")
				if i == 0 {
					firstKey = key
				}
				sum := fmt.Sprintf("%x", sha256.Sum256(data))
				if kind != "direct" {
					check(svc.UploadArtifact(ctx, owner, record.ID, target.ID, key, int64(len(data)), sum, bytes.NewReader(data)))
				}
				update := AgentRecordUpdate{Status: "success", StorageTargetID: target.ID, FileName: "archive.tar", StoragePath: key, FileSize: int64(len(data)), Checksum: sum, StorageTransferMode: mode}
				for range 2 {
					check(svc.UpdateRecord(ctx, owner, record.ID, update))
				}
				if i == 0 && kind == "locked" {
					locked, err := records.SetLocked(ctx, record.ID, true)
					check(err)
					if !locked {
						t.Fatal("missing record to lock")
					}
				}
			}
			retained, err := records.ListSuccessfulByTask(ctx, task.ID)
			check(err)
			want := 1
			if kind == "partial" || kind == "locked" {
				want = 2
			}
			if len(notices.records) != 2 || len(retained) != want || retained[0].ID == first.ID {
				t.Fatalf("retained=%d notices=%d", len(retained), len(notices.records))
			}
			calls := dispatch.snapshot()
			if kind == "direct" {
				if len(calls) != 1 || calls[0].CmdType != model.AgentCommandTypeDeleteStorageObject || calls[0].NodeID != owner.ID || calls[0].Payload["storagePath"] != firstKey {
					t.Fatalf("unexpected remote cleanup %+v", calls)
				}
				return
			}
			if len(calls) != 0 {
				t.Fatal("master-relayed cleanup sent to agent")
			}
			_, err = os.Stat(filepath.Join(cfg["basePath"].(string), filepath.FromSlash(firstKey)))
			if kind == "relay" {
				if !os.IsNotExist(err) {
					t.Fatalf("old artifact was not removed: %v", err)
				}
			} else {
				check(err)
			}
		})
	}
}
