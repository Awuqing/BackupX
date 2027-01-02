package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/backup/retention"
	"backupx/server/internal/metrics"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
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
	for _, kind := range []string{"relay", "direct", "direct-failed", "direct-timeout", "direct-locked", "partial", "locked"} {
		t.Run(kind, func(t *testing.T) {
			svc, _, records, commands, owner, other := newAgentServicePoolTestHarness(t)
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
			first, err := records.FindByID(ctx, 1)
			check(err)
			mode := storage.TransferModeMasterRelay
			direct := strings.HasPrefix(kind, "direct")
			if direct {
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
				if !direct {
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
			pending, err := commands.ListPendingByNode(ctx, owner.ID)
			check(err)
			if direct {
				deleting, err := records.FindByID(ctx, first.ID)
				check(err)
				if deleting == nil || deleting.Status != model.BackupRecordStatusDeleting || deleting.RetentionPlan == "" {
					t.Fatal("expected durable removal plan outside successful backups")
				}
				if len(pending) != 1 || pending[0].Type != model.AgentCommandTypeDeleteStorageObject {
					t.Fatalf("unexpected delete queue: %d", len(pending))
				}
				retry := func() {
					execution.cleanupAgentBackups(ctx, task, &retained[0], backup.NewExecutionLogger(retained[0].ID, nil))
				}
				latest, err := records.FindByID(ctx, retained[0].ID)
				check(err)
				if !strings.Contains(latest.LogContent, "等待远端删除回执") || strings.Contains(latest.LogContent, "已清理") {
					t.Fatal("queued deletion was reported as complete")
				}
				if kind == "direct-locked" {
					_, err = records.SetLocked(ctx, first.ID, true)
					check(err)
					if cmd, err := svc.PollCommand(ctx, owner); cmd != nil || err != nil {
						t.Fatalf("locked record was dispatched: %v", err)
					}
					_, err = records.SetLocked(ctx, first.ID, false)
					check(err)
					retry()
				}
				command := claimRetentionCommand(t, svc, owner, firstKey)
				requireRetentionRecord(t, svc, first.ID, true)
				if err := svc.SubmitCommandResult(ctx, other, command, AgentCommandResult{Success: true}); err == nil {
					t.Fatal("wrong owner accepted")
				}
				retry()
				if next, err := svc.PollCommand(ctx, owner); err != nil || next != nil {
					t.Fatalf("requeued a dispatched command: %v", err)
				}
				if kind == "direct-locked" {
					if ok, err := records.SetLocked(ctx, first.ID, true); ok || !errors.Is(err, repository.ErrRetentionInProgress) {
						t.Fatalf("locked archive after dispatch: %v", err)
					}
				}
				if kind == "direct-failed" || kind == "direct-timeout" {
					if kind == "direct-timeout" {
						svc.processStaleCommands(ctx, time.Now().UTC().Add(time.Minute))
					} else {
						check(svc.SubmitCommandResult(ctx, owner, command, AgentCommandResult{ErrorMessage: "permission denied"}))
					}
					requireRetentionRecord(t, svc, first.ID, true)
					retry()
					if ok, err := records.SetLocked(ctx, first.ID, true); ok || !errors.Is(err, repository.ErrRetentionInProgress) {
						t.Fatalf("reopened record on retry: %v", err)
					}
					next := claimRetentionCommand(t, svc, owner, firstKey)
					check(svc.SubmitCommandResult(ctx, owner, command, AgentCommandResult{Success: true}))
					requireRetentionRecord(t, svc, first.ID, true)
					command = next
				}
				for range 2 {
					check(svc.SubmitCommandResult(ctx, owner, command, AgentCommandResult{Success: true}))
				}
				requireRetentionRecord(t, svc, first.ID, false)
				requireRetentionRecord(t, svc, retained[0].ID, true)
				return
			}
			if len(pending) != 0 {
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

func claimRetentionCommand(t *testing.T, svc *AgentService, node *model.Node, key string) uint {
	t.Helper()
	cmd, err := svc.PollCommand(t.Context(), node)
	if err != nil || cmd == nil || cmd.Type != model.AgentCommandTypeDeleteStorageObject {
		t.Fatalf("missing deletion command: %v", err)
	}
	var payload struct{ StoragePath string }
	if err := json.Unmarshal(cmd.Payload, &payload); err != nil || payload.StoragePath != key {
		t.Fatalf("unexpected deletion path %q: %v", payload.StoragePath, err)
	}
	saved, err := svc.cmdRepo.FindByID(t.Context(), cmd.ID)
	if err != nil || saved == nil || saved.Payload != "" {
		t.Fatalf("claimed command retained private payload: %v", err)
	}
	return cmd.ID
}

func requireRetentionRecord(t *testing.T, svc *AgentService, id uint, want bool) {
	t.Helper()
	row, err := svc.recordRepo.FindByID(t.Context(), id)
	if err != nil || (row != nil) != want {
		t.Fatalf("record %d present=%v, want %v: %v", id, row != nil, want, err)
	}
}

func TestAgentRetentionTracksEachCopyAcrossRestarts(t *testing.T) {
	svc, db, records, _, owner, _ := newAgentServicePoolTestHarness(t)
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
	primary, err := svc.storageRepo.FindByID(ctx, 1)
	check(err)
	primary.ConfigCiphertext, err = svc.cipher.EncryptJSON(map[string]any{"basePath": t.TempDir(), "masterRelay": false})
	check(err)
	check(svc.storageRepo.Update(ctx, primary))
	config, err := svc.cipher.EncryptJSON(map[string]any{"basePath": t.TempDir(), "masterRelay": false})
	check(err)
	second := model.StorageTarget{Name: "second", Type: storage.TypeLocalDisk, Enabled: true, ConfigCiphertext: config}
	check(svc.storageRepo.Create(ctx, &second))
	task.StorageTargets = []model.StorageTarget{*primary, second}
	old, err := records.FindByID(ctx, 1)
	check(err)
	current := &model.BackupRecord{TaskID: task.ID, StorageTargetID: primary.ID, NodeID: owner.ID,
		Status: model.BackupRecordStatusRunning, StartedAt: old.StartedAt.Add(time.Minute)}
	check(records.Create(ctx, current))
	for _, row := range []*model.BackupRecord{old, current} {
		end := row.StartedAt.Add(time.Second)
		row.Status, row.CompletedAt = model.BackupRecordStatusSuccess, &end
		row.StorageTransferMode = storage.TransferModeDirect
		row.StoragePath = backup.BuildRecordStorageKey(task.Type, row.StartedAt, row.ID, "backup.tar")
		row.StorageUploadResults = fmt.Sprintf(`[{"storageTargetId":%d,"status":"success","transferMode":"direct"},{"storageTargetId":%d,"status":"success","transferMode":"direct"}]`, primary.ID, second.ID)
		check(records.Update(ctx, row))
	}
	run := func() {
		execution, _ := hookAgentCompletion(t, svc)
		execution.cleanupAgentBackups(ctx, task, current, backup.NewExecutionLogger(current.ID, nil))
	}
	// 不允许一份命令已可领取、另一份尚未关联。
	check(db.Exec("CREATE TRIGGER reject_plan BEFORE UPDATE OF retention_plan ON backup_records BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	run()
	check(db.Exec("DROP TRIGGER reject_plan").Error)
	if cmd, err := svc.PollCommand(ctx, owner); cmd != nil || err != nil {
		t.Fatalf("partially persisted batch: %v", err)
	}
	run()
	first := claimRetentionCommand(t, svc, owner, old.StoragePath)
	// 一条已领取时，撤销其余待领取命令的尝试必须整体回滚。
	if locked, err := records.SetLocked(ctx, old.ID, true); locked || !errors.Is(err, repository.ErrRetentionInProgress) {
		t.Fatalf("partial cancellation allowed: %v", err)
	}
	last := claimRetentionCommand(t, svc, owner, old.StoragePath)
	ok := AgentCommandResult{Success: true}
	check(svc.SubmitCommandResult(ctx, owner, last, ok))
	requireRetentionRecord(t, svc, old.ID, true)
	inFlight, err := records.FindByID(ctx, old.ID)
	check(err)
	if inFlight.Status != model.BackupRecordStatusDeleting || inFlight.Locked {
		t.Fatal("partial removal marked usable")
	}
	check(svc.SubmitCommandResult(ctx, owner, first, AgentCommandResult{ErrorMessage: "permission denied"}))
	svc = NewAgentService(svc.nodeRepo, svc.taskRepo, repository.NewBackupRecordRepository(db), svc.storageRepo,
		repository.NewAgentCommandRepository(db), svc.cipher, svc.registry)
	run()
	retry := claimRetentionCommand(t, svc, owner, old.StoragePath)
	if extra, err := svc.PollCommand(ctx, owner); err != nil || extra != nil {
		t.Fatalf("successful copy was retried: %v", err)
	}
	check(svc.SubmitCommandResult(ctx, owner, first, ok))
	requireRetentionRecord(t, svc, old.ID, true)
	check(db.Exec("CREATE TRIGGER reject_finish BEFORE DELETE ON backup_records BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	if err := svc.SubmitCommandResult(ctx, owner, retry, ok); err == nil {
		t.Fatal("failed finalization acknowledged")
	}
	check(db.Exec("DROP TRIGGER reject_finish").Error)
	requireRetentionRecord(t, svc, old.ID, true)
	check(svc.SubmitCommandResult(ctx, owner, retry, ok))
	requireRetentionRecord(t, svc, old.ID, false)
	requireRetentionRecord(t, svc, current.ID, true)
}
