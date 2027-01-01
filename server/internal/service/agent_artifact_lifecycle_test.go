package service

import (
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
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
)

func TestAgentPITRValidatesAndReservesOriginalBaseline(t *testing.T) {
	ctx := t.Context()
	s, _, records, _, node, _ := newAgentServicePoolTestHarness(t)
	task, err := s.taskRepo.FindByID(ctx, 1)
	if err != nil || task == nil {
		t.Fatalf("task: %v", err)
	}
	task.Type, task.DBHost, task.DBPort, task.DBName = "mysql", "db", 3306, "*"
	task.NodeID, task.NodePoolTag = node.ID, ""
	task.ExtraConfig = `{"mysqlPitr":true,"fullIntervalHours":24}`
	task.DBPasswordCiphertext = "incomplete"
	if err := s.taskRepo.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if spec, err := s.GetTaskSpec(ctx, node, task.ID, 1); err == nil || spec != nil || !strings.Contains(err.Error(), "decrypt db password") {
		t.Fatalf("invalid config error: %v", err)
	}
	task.DBPasswordCiphertext, err = s.cipher.Encrypt([]byte("fixture-value"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.taskRepo.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	spec, err := s.GetTaskSpec(ctx, node, task.ID, 1)
	if err != nil || spec == nil || !spec.MySQLPITR || spec.MySQLBase != nil || spec.DBPassword != "fixture-value" {
		t.Fatalf("initial full backup config: %v", err)
	}
	base, err := records.FindByID(ctx, 1)
	if err != nil || base == nil {
		t.Fatalf("base: %v", err)
	}
	at := time.Now().UTC().Truncate(time.Second)
	cp := backup.MySQLCheckpoint{ServerUUID: "fixture", Source: "db:3306", Full: true, StartFile: "bin.000001", EndFile: "bin.000001", StartPosition: 4, EndPosition: 4, BaselineAt: at, CapturedAt: at}
	report := AgentRecordUpdate{Status: "success", StorageTargetID: 1, StoragePath: backup.BuildRecordStorageKey(task.Type, base.StartedAt, base.ID, "full.sql"), FileName: "full.sql"}
	for _, bad := range []*backup.MySQLCheckpoint{nil, {}, {ServerUUID: "fixture", Source: "other:3306", Full: true, StartFile: "bin.000001", EndFile: "bin.000001", StartPosition: 4, EndPosition: 4, BaselineAt: at, CapturedAt: at}} {
		report.MySQLCheckpoint = bad
		requireDeliveryError(t, s.UpdateRecord(ctx, node, base.ID, report), "MYSQL_PITR_INVALID")
	}
	report.MySQLCheckpoint = &cp
	if err := s.UpdateRecord(ctx, node, base.ID, report); err != nil {
		t.Fatal(err)
	}
	next := &model.BackupRecord{TaskID: task.ID, NodeID: node.ID, StorageTargetID: 1, Status: "running", StartedAt: time.Now().UTC()}
	if err := records.Create(ctx, next); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetTaskSpec(ctx, node, task.ID)
	requireDeliveryError(t, err, "MYSQL_PITR_INVALID")
	spec, err = s.GetTaskSpec(ctx, node, task.ID, next.ID)
	if err != nil || spec == nil || spec.BaseRecordID != base.ID || spec.MySQLBase == nil || spec.MySQLBase.ServerUUID != cp.ServerUUID {
		t.Fatalf("unavailable baseline: %v", err)
	}
	reserved, err := records.FindByID(ctx, next.ID)
	if err != nil || reserved == nil || reserved.BaseRecordID != base.ID || reserved.BackupKind != model.BackupKindBinlog {
		t.Fatalf("baseline not reserved: %v", err)
	}
	cp.Full = false
	cp.EndPosition = 80
	cp.CapturedAt = at.Add(time.Minute)
	cp.Files = []string{cp.StartFile}
	report = AgentRecordUpdate{Status: "success", MySQLCheckpoint: &cp, BaseRecordID: 999, StorageTargetID: 1, FileName: "logs.tar", StoragePath: backup.BuildRecordStorageKey(task.Type, next.StartedAt, next.ID, "logs.tar")}
	requireDeliveryError(t, s.UpdateRecord(ctx, node, next.ID, report), "MYSQL_PITR_INVALID")
	report.BaseRecordID = base.ID
	cp.ServerUUID = "different-server"
	requireDeliveryError(t, s.UpdateRecord(ctx, node, next.ID, report), "MYSQL_PITR_INVALID")
	cp.ServerUUID = "fixture"
	if err := s.UpdateRecord(ctx, node, next.ID, report); err != nil {
		t.Fatal(err)
	}
	done, err := records.FindByID(ctx, next.ID)
	if err != nil || done == nil || done.Status != "success" || done.BaseRecordID != base.ID || done.BackupKind != model.BackupKindBinlog {
		t.Fatalf("binlog not linked: %v", err)
	}
	var saved backup.MySQLCheckpoint
	if err := json.Unmarshal([]byte(done.MySQLCheckpoint), &saved); err != nil || saved.Validate() != nil || saved.Full || saved.EndPosition != 80 || saved.ServerUUID != cp.ServerUUID {
		t.Fatalf("checkpoint=%+v err=%v", saved, err)
	}
}

func TestAgentRelayRejectsIncompleteObjectsAndCleansStaging(t *testing.T) {
	ctx := t.Context()
	s, _, records, _, node, _ := newAgentServicePoolTestHarness(t)
	record, err := records.FindByID(ctx, 1)
	if err != nil || record == nil {
		t.Fatalf("record: %v", err)
	}
	target, err := s.storageRepo.FindByID(ctx, 1)
	if err != nil || target == nil {
		t.Fatalf("target: %v", err)
	}
	var cfg storage.LocalDiskConfig
	if err := s.cipher.DecryptJSON(target.ConfigCiphertext, &cfg); err != nil {
		t.Fatal(err)
	}
	key := backup.BuildRecordStorageKey("file", record.StartedAt, record.ID, "bundle.tar")
	path := filepath.Join(cfg.BasePath, filepath.FromSlash(key))
	const data = "relay artifact"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	upload := func(id, target uint, size int64, digest string) error {
		return s.UploadArtifact(ctx, node, id, target, key, size, digest, strings.NewReader(data))
	}
	requireDeliveryError(t, s.UploadArtifact(ctx, node, 1, 1, key, 1, sum, nil), "AGENT_ARTIFACT_INVALID")
	requireDeliveryError(t, upload(999, 1, 1, sum), "BACKUP_RECORD_NOT_FOUND")
	requireDeliveryError(t, upload(1, 99, 1, sum), "BACKUP_STORAGE_TARGET_FORBIDDEN")
	requireDeliveryError(t, upload(1, 1, -1, sum), "AGENT_ARTIFACT_INVALID")
	registry := s.registry
	s.registry = storage.NewRegistry()
	if err := upload(1, 1, int64(len(data)), sum); err == nil || !strings.Contains(err.Error(), "create master relay provider") {
		t.Fatalf("provider error: %v", err)
	}
	s.registry = registry
	if err := upload(1, 1, int64(len(data)), strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "integrity mismatch") {
		t.Fatalf("checksum error: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("left checksum-mismatched data: %v", err)
	}
	factory, ok := s.registry.Factory(storage.TypeLocalDisk)
	if !ok {
		t.Fatal("missing local factory")
	}
	probe := &interruptedCopyFactory{ProviderFactory: factory, stage: "upload"}
	s.registry.Register(probe)
	if err := upload(1, 1, int64(len(data)), sum); err == nil || !strings.Contains(err.Error(), "write rejected") {
		t.Fatalf("write error: %v", err)
	}
	probe.stage = ""
	if err := upload(1, 1, int64(len(data)), sum); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRecord(ctx, node, 1, AgentRecordUpdate{Status: "success", StorageTargetID: 1, StoragePath: key, Checksum: sum, FileSize: int64(len(data))}); err != nil {
		t.Fatal(err)
	}
	requireDeliveryError(t, upload(1, 1, 1, sum), "BACKUP_RECORD_TERMINAL")
	if got, err := os.ReadFile(path); err != nil || string(got) != data || probe.opened != probe.closed {
		t.Fatalf("committed relay was changed or leaked: %v", err)
	}
}

type agentStorageReadFailure struct {
	repository.StorageTargetRepository
	err error
}

func (f agentStorageReadFailure) FindByID(context.Context, uint) (*model.StorageTarget, error) {
	return nil, f.err
}

func TestAgentStorageFailureDoesNotPublishSuccess(t *testing.T) {
	ctx := t.Context()
	s, _, records, _, node, _ := newAgentServicePoolTestHarness(t)
	original := s.storageRepo
	missing := errors.New("target unavailable")
	s.storageRepo = agentStorageReadFailure{original, missing}
	if _, err := s.GetTaskSpec(ctx, node, 1, 1); !errors.Is(err, missing) {
		t.Fatalf("spec read: %v", err)
	}
	upload := func() error { return s.UploadArtifact(ctx, node, 1, 1, "bundle.tar", 1, "", strings.NewReader("x")) }
	if err := upload(); !errors.Is(err, missing) {
		t.Fatalf("upload: %v", err)
	}
	report := AgentRecordUpdate{StorageTargetID: 1, Status: "success"}
	if err := s.UpdateRecord(ctx, node, 1, report); !errors.Is(err, missing) {
		t.Fatalf("status update: %v", err)
	}
	s.storageRepo = agentStorageReadFailure{original, nil}
	requireDeliveryError(t, upload(), "AGENT_ARTIFACT_RELAY_UNSUPPORTED")
	requireDeliveryError(t, s.UpdateRecord(ctx, node, 1, report), "BACKUP_STORAGE_TARGET_INVALID")
	s.storageRepo = original
	target, err := original.FindByID(ctx, 1)
	if err != nil || target == nil {
		t.Fatalf("target: %v", err)
	}
	target.ConfigCiphertext = "damaged"
	if err := original.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTaskSpec(ctx, node, 1, 1); err == nil || !strings.Contains(err.Error(), "decrypt storage config") {
		t.Fatalf("spec: %v", err)
	}
	if err := upload(); err == nil || !strings.Contains(err.Error(), "decrypt storage config") {
		t.Fatalf("upload: %v", err)
	}
	if err := s.UpdateRecord(ctx, node, 1, report); err == nil || !strings.Contains(err.Error(), "decrypt storage config") {
		t.Fatalf("update: %v", err)
	}
	saved, err := records.FindByID(ctx, 1)
	if err != nil || saved == nil || saved.Status != "running" || saved.CompletedAt != nil {
		t.Fatalf("record changed after failed report: %v", err)
	}
}

func TestAgentCanceledOperationsAndFailedReceiptRetry(t *testing.T) {
	ctx := t.Context()
	s, _, records, commands, node, _ := newAgentServicePoolTestHarness(t)
	stopped, stop := context.WithCancel(ctx)
	stop()
	assertCanceled := func(err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation: %v", err)
		}
	}
	_, err := s.AuthenticatedNode(stopped, node.Token)
	assertCanceled(err)
	_, err = s.GetTaskSpec(stopped, node, 1, 1)
	assertCanceled(err)
	_, err = s.EnqueueCommand(stopped, node.ID, model.AgentCommandTypeRunTask, map[string]any{"recordId": 1})
	assertCanceled(err)
	_, err = s.PollCommand(stopped, node)
	assertCanceled(err)
	assertCanceled(s.SubmitCommandResult(stopped, node, 1, AgentCommandResult{}))
	assertCanceled(s.UpdateRecord(stopped, node, 1, AgentRecordUpdate{Status: "failed"}))
	assertCanceled(s.UploadArtifact(stopped, node, 1, 1, "test", 1, "", strings.NewReader("x")))
	id, err := s.EnqueueCommand(ctx, node.ID, model.AgentCommandTypeRunTask, map[string]any{"recordId": 1})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := s.PollCommand(ctx, node)
	if err != nil || cmd == nil || cmd.ID != id {
		t.Fatalf("poll: %v err=%v", cmd, err)
	}
	failed := AgentCommandResult{ErrorMessage: "interrupted"}
	writeErr := errors.New("temporary write failure")
	s.recordRepo = &failingUpdateBackupRecordRepository{BackupRecordRepository: records, updateErr: writeErr}
	if err := s.SubmitCommandResult(ctx, node, id, failed); !errors.Is(err, writeErr) {
		t.Fatalf("write error lost: %v", err)
	}
	s.recordRepo = records
	if err := s.SubmitCommandResult(ctx, node, id, AgentCommandResult{Success: true}); err != nil {
		t.Fatal(err)
	}
	row, err := commands.FindByID(ctx, id)
	if err != nil || row == nil || row.Status != "failed" || row.ErrorMessage != failed.ErrorMessage {
		t.Fatalf("terminal command was modified: %+v %v", row, err)
	}
	if err := s.SubmitCommandResult(ctx, node, id, failed); err != nil {
		t.Fatal(err)
	}
	saved, err := records.FindByID(ctx, 1)
	if err != nil || saved == nil || saved.Status != "failed" || saved.CompletedAt == nil || !strings.Contains(saved.ErrorMessage, failed.ErrorMessage) {
		t.Fatalf("receipt not reconciled: %+v %v", saved, err)
	}
}
