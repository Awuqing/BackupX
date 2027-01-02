package service

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"backupx/server/internal/agent"
	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"gorm.io/gorm"
)

func retentionCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func retentionConflict(t *testing.T, err error) {
	t.Helper()
	var app *apperror.AppError
	if !errors.As(err, &app) || app.Status != http.StatusConflict {
		t.Fatalf("expected conflict while deleting, got %v", err)
	}
}

type retentionFixture struct {
	svc          *AgentService
	db           *gorm.DB
	node         *model.Node
	task         *model.BackupTask
	old, current *model.BackupRecord
	base         string
}

func newRetentionFixture(t *testing.T) *retentionFixture {
	t.Helper()
	f := prepareRetentionFixture(t)
	f.rotate(t)
	return f
}

func prepareRetentionFixture(t *testing.T) *retentionFixture {
	t.Helper()
	ctx := t.Context()
	svc, db, records, _, node, _ := newAgentServicePoolTestHarness(t)
	task, err := svc.taskRepo.FindByID(ctx, 1)
	retentionCheck(t, err)
	task.MaxBackups = 1
	target, err := svc.storageRepo.FindByID(ctx, 1)
	retentionCheck(t, err)
	base := t.TempDir()
	target.ConfigCiphertext, err = svc.cipher.EncryptJSON(map[string]any{"basePath": base, "masterRelay": false})
	retentionCheck(t, err)
	retentionCheck(t, svc.storageRepo.Update(ctx, target))
	old, err := records.FindByID(ctx, 1)
	retentionCheck(t, err)
	current := &model.BackupRecord{TaskID: task.ID, StorageTargetID: target.ID, NodeID: node.ID, Status: model.BackupRecordStatusRunning, StartedAt: old.StartedAt.Add(time.Minute)}
	retentionCheck(t, records.Create(ctx, current))
	for _, r := range []*model.BackupRecord{old, current} {
		end := r.StartedAt.Add(time.Second)
		r.Status, r.CompletedAt, r.BackupKind = model.BackupRecordStatusSuccess, &end, model.BackupKindFull
		r.StorageTransferMode = storage.TransferModeDirect
		r.FileSize = int64(len(fmt.Sprint(r.ID)))
		r.StoragePath = backup.BuildRecordStorageKey(task.Type, r.StartedAt, r.ID, "archive.tar")
		retentionCheck(t, records.Update(ctx, r))
		path := filepath.Join(base, filepath.FromSlash(r.StoragePath))
		retentionCheck(t, os.MkdirAll(filepath.Dir(path), 0700))
		retentionCheck(t, os.WriteFile(path, []byte(fmt.Sprint(r.ID)), 0600))
	}
	return &retentionFixture{svc, db, node, task, old, current, base}
}

func (f *retentionFixture) rotate(t *testing.T) {
	exec, _ := hookAgentCompletion(t, f.svc)
	exec.cleanupAgentBackups(t.Context(), f.task, f.current, backup.NewExecutionLogger(f.current.ID, nil))
}

func (f *retentionFixture) restart() {
	s := f.svc
	f.svc = NewAgentService(s.nodeRepo, s.taskRepo, repository.NewBackupRecordRepository(f.db), s.storageRepo, repository.NewAgentCommandRepository(f.db), s.cipher, s.registry)
}

func (f *retentionFixture) claim(t *testing.T) *AgentCommandPayload {
	t.Helper()
	cmd, err := f.svc.PollCommand(t.Context(), f.node)
	retentionCheck(t, err)
	if cmd == nil || cmd.Type != model.AgentCommandTypeDeleteStorageObject {
		t.Fatal("expected archive deletion")
	}
	return cmd
}

func (f *retentionFixture) execute(t *testing.T, cmd *AgentCommandPayload) {
	t.Helper()
	var request struct {
		TargetType, StoragePath string
		TargetConfig            map[string]any
	}
	retentionCheck(t, json.Unmarshal(cmd.Payload, &request))
	if request.StoragePath != f.old.StoragePath || request.TargetConfig["basePath"] != f.base {
		t.Fatal("unexpected deletion target")
	}
	executor := agent.NewExecutor(nil, t.TempDir())
	retentionCheck(t, executor.DeleteStorageObject(t.Context(), request.TargetType, request.TargetConfig, request.StoragePath))
	retentionCheck(t, f.svc.SubmitCommandResult(t.Context(), f.node, cmd.ID, AgentCommandResult{Success: true}))
}

func (f *retentionFixture) updateTarget(t *testing.T, base string) error {
	s := NewStorageTargetService(f.svc.storageRepo, nil, f.svc.registry, f.svc.cipher)
	_, err := s.Update(t.Context(), 1, StorageTargetUpsertInput{Name: "local", Type: storage.TypeLocalDisk, Enabled: true, Config: map[string]any{"basePath": base, "masterRelay": false}})
	return err
}

func TestAgentRetentionLockAfterClaim(t *testing.T) {
	f := newRetentionFixture(t)
	cmd := f.claim(t)
	f.restart()
	f.assertUnavailable(t)
	api := NewBackupRecordService(f.svc.recordRepo, nil, nil)
	_, lockErr := api.SetLock(t.Context(), f.old.ID, true)
	f.execute(t, cmd)
	if _, err := os.Stat(filepath.Join(f.base, f.old.StoragePath)); !os.IsNotExist(err) {
		t.Fatalf("old archive not deleted: %v", err)
	}
	if lockErr == nil {
		t.Fatal("SetLock succeeded although the claimed command deleted the physical archive")
	}
	retentionConflict(t, lockErr)
	requireRetentionRecord(t, f.svc, f.old.ID, false)
	_, err := os.Stat(filepath.Join(f.base, f.current.StoragePath))
	retentionCheck(t, err)
}

func (f *retentionFixture) assertUnavailable(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	records := f.svc.recordRepo
	row, err := records.FindByID(ctx, f.old.ID)
	retentionCheck(t, err)
	if row == nil || row.Locked || row.Status != model.BackupRecordStatusDeleting || row.RetentionPlan == "" {
		t.Fatal("in-flight deletion not marked unavailable")
	}
	use, _ := hookAgentCompletion(t, f.svc)
	_, err = use.DownloadRecord(ctx, row.ID)
	retentionConflict(t, err)
	if _, err := (&RestoreService{records: records}).restoreRecord(ctx, row.ID); err == nil {
		t.Fatal("restore accepted a deleting backup")
	}
	canDelete, err := records.CanRemove(ctx, row.ID)
	retentionCheck(t, err)
	if canDelete {
		t.Fatal("manual removal admitted a second deletion")
	}
	dependent := &model.BackupRecord{TaskID: f.task.ID, NodeID: f.node.ID, Status: model.BackupRecordStatusRunning, StartedAt: time.Now().UTC()}
	retentionCheck(t, records.Create(ctx, dependent))
	reserved, err := records.ReserveBase(ctx, dependent.ID, row.ID, model.BackupKindDifferential)
	retentionCheck(t, err)
	if reserved {
		t.Fatal("deleting backup reserved as differential base")
	}
}

func TestAgentRetentionPendingLockCancelsCommand(t *testing.T) {
	f := newRetentionFixture(t)
	f.restart()
	ctx := t.Context()
	pending, err := f.svc.cmdRepo.ListPendingByNode(ctx, f.node.ID)
	retentionCheck(t, err)
	if len(pending) != 1 {
		t.Fatal("missing deletion")
	}
	api := NewBackupRecordService(f.svc.recordRepo, nil, nil)
	locked, err := api.SetLock(ctx, f.old.ID, true)
	retentionCheck(t, err)
	if !locked.Locked || locked.Status != model.BackupRecordStatusSuccess {
		t.Fatal("lock not committed")
	}
	cmd, err := f.svc.cmdRepo.FindByID(ctx, pending[0].ID)
	retentionCheck(t, err)
	if cmd.Status != model.AgentCommandStatusCanceled || cmd.Payload != "" {
		t.Fatal("cancelled command was not cleared")
	}
	f.rotate(t)
	if cmd, err := f.svc.PollCommand(ctx, f.node); cmd != nil || err != nil {
		t.Fatalf("unexpected dispatch: %v", err)
	}
	_, err = os.Stat(filepath.Join(f.base, f.old.StoragePath))
	retentionCheck(t, err)
}

func TestAgentRetentionConcurrentLockAndClaim(t *testing.T) {
	f := newRetentionFixture(t)
	ctx := t.Context()
	api := NewBackupRecordService(f.svc.recordRepo, nil, nil)
	var wg sync.WaitGroup
	var lockErr, pollErr error
	var cmd *AgentCommandPayload
	start := make(chan struct{})
	wg.Go(func() {
		<-start
		_, lockErr = api.SetLock(ctx, f.old.ID, true)
	})
	wg.Go(func() {
		<-start
		cmd, pollErr = f.svc.PollCommand(ctx, f.node)
	})
	close(start)
	wg.Wait()
	retentionCheck(t, pollErr)
	if cmd != nil {
		retentionConflict(t, lockErr)
		f.execute(t, cmd)
		requireRetentionRecord(t, f.svc, f.old.ID, false)
		return
	}
	retentionCheck(t, lockErr)
	row, err := f.svc.recordRepo.FindByID(ctx, f.old.ID)
	retentionCheck(t, err)
	if row == nil || !row.Locked || row.RetentionPlan != "" || row.Status != model.BackupRecordStatusSuccess {
		t.Fatal("lock did not protect the archive")
	}
	_, err = os.Stat(filepath.Join(f.base, f.old.StoragePath))
	retentionCheck(t, err)
}

func TestAgentRetentionChecksConfigurationOnLockClaimAndReceipt(t *testing.T) {
	for _, phase := range []string{"lock", "claim", "receipt"} {
		t.Run(phase, func(t *testing.T) {
			f := newRetentionFixture(t)
			ctx := t.Context()
			var cmd *AgentCommandPayload
			if phase == "receipt" {
				cmd = f.claim(t)
			}
			// 模拟绕过正常编辑入口的旧配置恢复。旧路径的成功回执不能删掉现有记录。
			encrypted, err := f.svc.cipher.EncryptJSON(map[string]any{"basePath": t.TempDir(), "masterRelay": false})
			retentionCheck(t, err)
			retentionCheck(t, f.db.Model(&model.StorageTarget{}).Where("id = ?", 1).UpdateColumn("config_ciphertext", encrypted).Error)
			f.restart()
			if phase == "lock" {
				_, err = NewBackupRecordService(f.svc.recordRepo, nil, nil).SetLock(ctx, f.old.ID, true)
				retentionConflict(t, err)
			} else if phase == "receipt" {
				f.execute(t, cmd)
			} else if got, err := f.svc.PollCommand(ctx, f.node); got != nil || err != nil {
				t.Fatalf("stale command returned: %v", err)
			}
			f.assertUnavailable(t)
		})
	}
}

func TestAgentRetentionMixedCopiesReserveBeforeIO(t *testing.T) {
	f := prepareRetentionFixture(t)
	ctx := t.Context()
	local := t.TempDir()
	config, err := f.svc.cipher.EncryptJSON(map[string]any{"basePath": local, "masterRelay": true})
	retentionCheck(t, err)
	target := model.StorageTarget{Name: "relay", Type: storage.TypeLocalDisk, Enabled: true, ConfigCiphertext: config}
	retentionCheck(t, f.svc.storageRepo.Create(ctx, &target))
	primary, err := f.svc.storageRepo.FindByID(ctx, 1)
	retentionCheck(t, err)
	f.task.StorageTargets = []model.StorageTarget{*primary, target}
	retentionCheck(t, f.svc.taskRepo.Update(ctx, f.task))
	for _, record := range []*model.BackupRecord{f.old, f.current} {
		record.StorageUploadResults = fmt.Sprintf(`[{"storageTargetId":1,"status":"success","transferMode":"direct"},{"storageTargetId":%d,"status":"success","transferMode":"master_relay"}]`, target.ID)
		retentionCheck(t, f.svc.recordRepo.Update(ctx, record))
		path := filepath.Join(local, record.StoragePath)
		retentionCheck(t, os.MkdirAll(filepath.Dir(path), 0700))
		retentionCheck(t, os.WriteFile(path, []byte("replica"), 0600))
	}
	// 在计划落库失败时，连 Master 可直接删除的副本也必须保留。
	path := filepath.Join(local, f.old.StoragePath)
	retentionCheck(t, f.db.Exec("CREATE TRIGGER reject_mixed BEFORE UPDATE OF retention_plan ON backup_records BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
	f.rotate(t)
	_, err = os.Stat(path)
	retentionCheck(t, err)
	retentionCheck(t, f.db.Exec("DROP TRIGGER reject_mixed").Error)
	f.rotate(t)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("relay copy still present: %v", err)
	}
	f.restart()
	f.assertUnavailable(t)
	// 晚到的中转请求不能在已确认删除的位置重新创建孤儿文件。
	const data = "late copy"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	err = f.svc.UploadArtifact(ctx, f.node, f.old.ID, target.ID, f.old.StoragePath, int64(len(data)), sum, strings.NewReader(data))
	var app *apperror.AppError
	if !errors.As(err, &app) || app.Code != "BACKUP_RECORD_TERMINAL" {
		t.Errorf("late upload not rejected as terminal: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("late upload recreated a removed relay copy: %v", err)
	}
	retentionCheck(t, f.svc.UpdateRecord(ctx, f.node, f.old.ID, AgentRecordUpdate{Status: model.BackupRecordStatusSuccess, StorageTargetID: 9999}))
	_, err = NewBackupRecordService(f.svc.recordRepo, nil, nil).SetLock(ctx, f.old.ID, true)
	retentionConflict(t, err)
	api := NewStorageTargetService(f.svc.storageRepo, nil, f.svc.registry, f.svc.cipher)
	_, err = api.Update(ctx, target.ID, StorageTargetUpsertInput{Name: target.Name, Type: target.Type, Enabled: true, Config: map[string]any{"basePath": t.TempDir(), "masterRelay": true}})
	retentionConflict(t, err)
	f.execute(t, f.claim(t))
	requireRetentionRecord(t, f.svc, f.old.ID, false)
	_, err = os.Stat(filepath.Join(local, f.current.StoragePath))
	retentionCheck(t, err)
}

func TestAgentRetentionKeepsOwnerBetweenAttempts(t *testing.T) {
	f := newRetentionFixture(t)
	ctx := t.Context()
	// 节点池重新调度后，旧归档是该节点唯一的依赖。失败到重试之间没有活动命令。
	retentionCheck(t, f.db.Model(&model.BackupRecord{}).Where("id = ?", f.current.ID).UpdateColumn("node_id", 0).Error)
	cmd := f.claim(t)
	retentionCheck(t, f.svc.SubmitCommandResult(ctx, f.node, cmd.ID, AgentCommandResult{ErrorMessage: "temporary failure"}))
	f.restart()
	refs, err := f.svc.nodeRepo.References(ctx, f.node.ID)
	retentionCheck(t, err)
	deleted, err := f.svc.nodeRepo.DeleteIfUnused(ctx, f.node.ID, f.node.Name)
	retentionCheck(t, err)
	if refs == nil || refs.BackupCount != 1 || refs.CanDelete || deleted {
		t.Fatalf("owner unprotected between retries: refs=%+v deleted=%t", refs, deleted)
	}
	f.rotate(t)
	f.execute(t, f.claim(t))
	deleted, err = f.svc.nodeRepo.DeleteIfUnused(ctx, f.node.ID, f.node.Name)
	retentionCheck(t, err)
	if !deleted {
		t.Fatal("node still reserved after final receipt")
	}
}

func TestAgentRetentionChargesBytesUntilReceipt(t *testing.T) {
	f := prepareRetentionFixture(t)
	check := func(want int64) {
		t.Helper()
		usage, err := f.svc.recordRepo.TargetStorageUsage(t.Context(), 1, 0)
		retentionCheck(t, err)
		if usage.PrimaryBytes != want || usage.TotalSize != want {
			t.Errorf("expected %d bytes charged, got %+v", want, usage)
		}
	}
	both := f.old.FileSize + f.current.FileSize
	check(both)
	f.rotate(t)
	check(both)
	cmd := f.claim(t)
	check(both)
	f.execute(t, cmd)
	check(f.current.FileSize)
}

func TestAgentRetentionProtectsBaseUntilChildIsRemoved(t *testing.T) {
	f := prepareRetentionFixture(t)
	ctx := t.Context()
	records := f.svc.recordRepo
	// 已经在清理的差异归档，在收到回执前仍可能被保留锁救回。
	base := &model.BackupRecord{TaskID: f.task.ID, NodeID: f.node.ID, StorageTargetID: 1, Status: model.BackupRecordStatusSuccess, BackupKind: model.BackupKindFull, StartedAt: f.old.StartedAt.Add(-time.Hour), StoragePath: "base.tar", Locked: true}
	retentionCheck(t, records.Create(ctx, base))
	f.old.BackupKind, f.old.BaseRecordID = model.BackupKindDifferential, base.ID
	retentionCheck(t, records.Update(ctx, f.old))
	f.rotate(t)
	cmd := f.claim(t)
	n, err := records.CountDependentDifferentials(ctx, base.ID)
	retentionCheck(t, err)
	if n != 1 {
		t.Fatal("in-flight differential lost base protection")
	}
	f.execute(t, cmd)
	n, err = records.CountDependentDifferentials(ctx, base.ID)
	retentionCheck(t, err)
	if n != 0 {
		t.Fatal("removed differential still reserves base")
	}
}

func TestAgentRetentionTargetMigration(t *testing.T) {
	f := newRetentionFixture(t)
	next := t.TempDir()
	original := filepath.Join(f.base, f.old.StoragePath)
	moved := filepath.Join(next, f.old.StoragePath)
	retentionCheck(t, os.MkdirAll(filepath.Dir(moved), 0700))
	retentionCheck(t, os.Rename(original, moved))
	err := f.updateTarget(t, next)
	if err == nil {
		f.execute(t, f.claim(t))
		_, stat := os.Stat(moved)
		retentionCheck(t, stat)
		requireRetentionRecord(t, f.svc, f.old.ID, true)
		t.Fatal("target changed despite outstanding retention")
	}
	retentionConflict(t, err)
	retentionCheck(t, os.Rename(moved, original))
	cmd := f.claim(t)
	retentionConflict(t, f.updateTarget(t, next))
	f.execute(t, cmd)
	requireRetentionRecord(t, f.svc, f.old.ID, false)
	retentionCheck(t, f.updateTarget(t, next))
}
