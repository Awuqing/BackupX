package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/rclone"
)

type rotationStore struct {
	rclone.S3Factory
	testStorageProvider
	deletes int
	onProbe func()
}

func (s *rotationStore) Type() storage.ProviderType { return storage.TypeS3 }

func (s *rotationStore) New(_ context.Context, config map[string]any) (storage.StorageProvider, error) {
	return &rotationProvider{&s.testStorageProvider, s, config["secretAccessKey"] == "renewed"}, nil
}

type rotationProvider struct {
	*testStorageProvider
	store *rotationStore
	valid bool
}

func (p *rotationProvider) Type() storage.ProviderType { return storage.TypeS3 }

func (p *rotationProvider) TestConnection(context.Context) error {
	if p.store.onProbe != nil {
		p.store.onProbe()
	}
	if !p.valid {
		return errors.New("expired storage credential")
	}
	return nil
}

func (p *rotationProvider) Delete(ctx context.Context, key string) error {
	p.store.deletes++
	if !p.valid {
		return errors.New("expired storage credential")
	}
	return p.testStorageProvider.Delete(ctx, key)
}

func mixedRetention(t *testing.T) (*retentionFixture, *rotationStore, *StorageTargetService, uint, StorageTargetUpsertInput) {
	t.Helper()
	ctx := t.Context()
	f := prepareRetentionFixture(t)
	store := &rotationStore{}
	store.objects = map[string][]byte{f.old.StoragePath: {1}, f.current.StoragePath: {2}}
	f.svc.registry.Register(store)
	api := NewStorageTargetService(f.svc.storageRepo, nil, f.svc.registry, f.svc.cipher)
	input := StorageTargetUpsertInput{Name: "replica", Type: storage.TypeS3, Enabled: true, Config: map[string]any{
		"endpoint": "https://s3.invalid", "bucket": "archives", "region": "test",
		"accessKeyId": "account", "secretAccessKey": "expired",
	}}
	target, err := api.Create(ctx, input)
	retentionCheck(t, err)
	primary, err := f.svc.storageRepo.FindByID(ctx, 1)
	retentionCheck(t, err)
	secondary, err := f.svc.storageRepo.FindByID(ctx, target.ID)
	retentionCheck(t, err)
	f.task.StorageTargets = []model.StorageTarget{*primary, *secondary}
	retentionCheck(t, f.svc.taskRepo.Update(ctx, f.task))
	for _, record := range []*model.BackupRecord{f.old, f.current} {
		record.StorageUploadResults = fmt.Sprintf(`[{"storageTargetId":1,"status":"success","transferMode":"direct"},{"storageTargetId":%d,"status":"success","transferMode":"direct"}]`, target.ID)
		retentionCheck(t, f.svc.recordRepo.Update(ctx, record))
	}
	input.Config["secretAccessKey"] = "renewed"
	f.rotate(t)
	if store.deletes != 1 || store.objects[f.old.StoragePath] == nil {
		t.Fatal("expected failed S3 delete")
	}
	return f, store, api, target.ID, input
}

func TestAgentRetentionRecoversRotatedCredential(t *testing.T) {
	f, store, api, id, input := mixedRetention(t)
	ctx := t.Context()
	f.execute(t, f.claim(t))
	if _, err := os.Stat(filepath.Join(f.base, f.old.StoragePath)); !os.IsNotExist(err) {
		t.Fatalf("agent copy still present: %v", err)
	}
	f.assertUnavailable(t)
	for _, key := range []string{"endpoint", "bucket", "region", "accessKeyId", "unknownRoutingOption"} {
		changed := input
		changed.Config = maps.Clone(input.Config)
		changed.Config[key] = "different"
		_, err := api.Update(ctx, id, changed)
		retentionConflict(t, err)
	}
	retentionCheck(t, api.TestConnection(ctx, StorageTargetTestInput{TargetID: &id, Payload: input}))
	_, err := api.Update(ctx, id, input)
	retentionCheck(t, err)
	f.restart()
	f.assertUnavailable(t)
	f.rotate(t)
	requireRetentionRecord(t, f.svc, f.old.ID, false)
	if store.deletes != 2 || store.objects[f.old.StoragePath] != nil || store.objects[f.current.StoragePath] == nil {
		t.Fatal("retry did not remove just the old S3 copy")
	}
	cmd, err := f.svc.PollCommand(ctx, f.node)
	retentionCheck(t, err)
	if cmd != nil {
		t.Fatal("successful agent delete was issued twice")
	}
}

func TestAgentRetentionSecretDuringDispatch(t *testing.T) {
	f, store, api, id, input := mixedRetention(t)
	ctx := t.Context()
	cmd := f.claim(t)
	old, err := f.svc.storageRepo.FindByID(ctx, id)
	retentionCheck(t, err)
	_, err = api.Update(ctx, id, input)
	retentionCheck(t, err)

	// S3 由 Master 清理，旧版本的完成信号不能确认新凭据下的副本。
	done, err := f.svc.cmdRepo.ConfirmLocalRemoval(ctx, f.old.ID, f.node.ID, id, repository.RetentionTargetVersion(old))
	if err == nil || done {
		t.Fatal("stale S3 confirmation was accepted")
	}
	// Agent 删除的是另一份本地文件，原来的命令仍有效。
	f.execute(t, cmd)
	f.assertUnavailable(t)
	f.rotate(t)
	requireRetentionRecord(t, f.svc, f.old.ID, false)
	if store.objects[f.old.StoragePath] != nil {
		t.Fatal("stale confirmation skipped S3 cleanup")
	}
}

func TestAgentRetentionSecretRejected(t *testing.T) {
	for _, test := range []string{"bad credential", "concurrent edit", "legacy plan", "write failed", "write skipped"} {
		t.Run(test, func(t *testing.T) {
			f, store, api, id, input := mixedRetention(t)
			ctx := t.Context()
			before, err := f.svc.storageRepo.FindByID(ctx, id)
			retentionCheck(t, err)
			switch test {
			case "bad credential":
				input.Config["secretAccessKey"] = "invalid"
			case "concurrent edit":
				store.onProbe = func() {
					renamed := *before
					renamed.Name = "new name"
					retentionCheck(t, f.svc.storageRepo.Update(ctx, &renamed))
				}
			case "legacy plan":
				retentionCheck(t, f.db.Exec("UPDATE backup_records SET retention_plan = json_remove(retention_plan, '$.Versions') WHERE id = ?", f.old.ID).Error)
			case "write failed":
				retentionCheck(t, f.db.Exec("CREATE TRIGGER fail_rotation BEFORE UPDATE OF retention_plan ON backup_records BEGIN SELECT RAISE(ABORT, 'write failed'); END").Error)
			case "write skipped":
				retentionCheck(t, f.db.Exec("CREATE TRIGGER skip_rotation BEFORE UPDATE OF retention_plan ON backup_records BEGIN SELECT RAISE(IGNORE); END").Error)
			}
			row, err := f.svc.recordRepo.FindByID(ctx, f.old.ID)
			retentionCheck(t, err)
			if _, err = api.Update(ctx, id, input); err == nil {
				t.Fatal("unsafe renewal succeeded")
			}
			after, err := f.svc.storageRepo.FindByID(ctx, id)
			retentionCheck(t, err)
			if after.ConfigCiphertext != before.ConfigCiphertext || (test == "concurrent edit" && after.Name != "new name") {
				t.Fatal("failed renewal overwrote storage configuration")
			}
			current, err := f.svc.recordRepo.FindByID(ctx, f.old.ID)
			retentionCheck(t, err)
			if current == nil || current.Status != model.BackupRecordStatusDeleting || current.RetentionPlan != row.RetentionPlan {
				t.Fatal("failed renewal changed the retention plan")
			}
		})
	}
}

func TestAgentRetentionSecretAcrossPlans(t *testing.T) {
	f, store, api, id, input := mixedRetention(t)
	ctx := t.Context()
	f.execute(t, f.claim(t))
	// 第二份历史记录也进入清理，第一份已经收到 Agent 回执，第二份尚未领取。
	second := f.current
	newest := &model.BackupRecord{
		TaskID: second.TaskID, NodeID: second.NodeID, StorageTargetID: second.StorageTargetID,
		Status: model.BackupRecordStatusRunning, StartedAt: second.StartedAt.Add(time.Minute),
	}
	retentionCheck(t, f.svc.recordRepo.Create(ctx, newest))
	newest.StorageUploadResults = second.StorageUploadResults
	newest.StorageTransferMode = storage.TransferModeDirect
	newest.Status, newest.BackupKind = model.BackupRecordStatusSuccess, model.BackupKindFull
	completed := newest.StartedAt.Add(time.Second)
	newest.CompletedAt = &completed
	newest.StoragePath = backup.BuildRecordStorageKey(f.task.Type, newest.StartedAt, newest.ID, "archive.tar")
	retentionCheck(t, f.svc.recordRepo.Update(ctx, newest))
	f.current = newest
	f.rotate(t)
	plans := func() []string {
		t.Helper()
		var items []string
		retentionCheck(t, f.db.Model(&model.BackupRecord{}).Where("status = ?", model.BackupRecordStatusDeleting).Order("id").Pluck("retention_plan", &items).Error)
		return items
	}
	before := plans()
	if len(before) != 2 {
		t.Fatalf("expected two plans, got %d", len(before))
	}
	retentionCheck(t, f.db.Exec(fmt.Sprintf("CREATE TRIGGER fail_plan BEFORE UPDATE OF retention_plan ON backup_records WHEN OLD.id = %d BEGIN SELECT RAISE(ABORT, 'write failed'); END", second.ID)).Error)
	if _, err := api.Update(ctx, id, input); err == nil {
		t.Fatal("renewal succeeded despite a failed second plan")
	}
	if got := plans(); len(got) != 2 || before[0] != got[0] || before[1] != got[1] {
		t.Fatal("partial plan migration")
	}
	retentionCheck(t, f.db.Exec("DROP TRIGGER fail_plan").Error)
	_, err := api.Update(ctx, id, input)
	retentionCheck(t, err)
	f.restart()
	f.rotate(t)
	requireRetentionRecord(t, f.svc, f.old.ID, false)
	f.old = second
	f.assertUnavailable(t)
	f.execute(t, f.claim(t))
	requireRetentionRecord(t, f.svc, second.ID, false)
	if len(store.objects) != 0 {
		t.Fatal("an S3 object was not retried")
	}
}
