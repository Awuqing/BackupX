package retention

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/storage"
)

type fakeRecordRepository struct {
	shared      map[uint]uint
	conflictErr error
	claimed     uint
	busy        uint
	records     []model.BackupRecord
	deleted     []uint
	deleteErrs  map[uint]error
}

func (r *fakeRecordRepository) SharedArchiveTargets(context.Context) (map[uint]uint, error) {
	return r.shared, r.conflictErr
}

func (r *fakeRecordRepository) TryRemove(id uint) func() {
	if r.claimed != 0 {
		return nil
	}
	r.claimed = id
	return func() { r.claimed = 0 }
}

func (r *fakeRecordRepository) CanRemove(_ context.Context, id uint) (bool, error) {
	return r.busy == 0 || r.busy != id, nil
}

func (r *fakeRecordRepository) Delete(_ context.Context, id uint) error {
	if err := r.deleteErrs[id]; err != nil {
		return err
	}
	r.deleted = append(r.deleted, id)
	return nil
}
func (r *fakeRecordRepository) ListSuccessfulByTask(_ context.Context, _ uint) ([]model.BackupRecord, error) {
	return r.records, nil
}
func (r *fakeRecordRepository) CountDependentDifferentials(_ context.Context, id uint) (int64, error) {
	var count int64
	for _, record := range r.records {
		if record.BaseRecordID != id {
			continue
		}
		deleted := false
		for _, deletedID := range r.deleted {
			if deletedID == record.ID {
				deleted = true
				break
			}
		}
		if !deleted {
			count++
		}
	}
	return count, nil
}

type fakeProvider struct {
	deleted []string
	failKey string
}

func (p *fakeProvider) Type() string                         { return storage.ProviderTypeLocalDisk }
func (p *fakeProvider) TestConnection(context.Context) error { return nil }
func (p *fakeProvider) Upload(context.Context, string, io.Reader, int64, map[string]string) error {
	return nil
}
func (p *fakeProvider) Download(context.Context, string) (io.ReadCloser, error) { return nil, nil }
func (p *fakeProvider) Delete(_ context.Context, objectKey string) error {
	if objectKey == p.failKey {
		return fmt.Errorf("delete failed")
	}
	p.deleted = append(p.deleted, objectKey)
	return nil
}
func (p *fakeProvider) List(context.Context, string) ([]storage.ObjectInfo, error) { return nil, nil }

func TestSelectRecordsToDelete(t *testing.T) {
	now := time.Date(2026, 3, 7, 16, 0, 0, 0, time.UTC)
	completedNew := now.Add(-24 * time.Hour)
	completedOld := now.Add(-15 * 24 * time.Hour)
	records := []model.BackupRecord{
		{ID: 3, CompletedAt: &completedNew},
		{ID: 2, CompletedAt: &completedNew},
		{ID: 1, CompletedAt: &completedOld},
	}
	selected := selectRecordsToDelete(records, 7, 2, now)
	if len(selected) != 1 || selected[0].ID != 1 {
		t.Fatalf("unexpected selected records: %#v", selected)
	}
}

func gfsRecord(id uint, ts time.Time, locked bool) model.BackupRecord {
	completed := ts
	return model.BackupRecord{ID: id, StartedAt: ts, CompletedAt: &completed, Locked: locked}
}

func gfsDay(y, m, d, h int) time.Time {
	return time.Date(y, time.Month(m), d, h, 0, 0, 0, time.UTC)
}

func deletedIDSet(records []model.BackupRecord) map[uint]bool {
	out := make(map[uint]bool, len(records))
	for i := range records {
		out[records[i].ID] = true
	}
	return out
}

func assertDeleted(t *testing.T, del []model.BackupRecord, want ...uint) {
	t.Helper()
	got := deletedIDSet(del)
	if len(got) != len(want) {
		t.Fatalf("deleted set size = %d %v, want %d %v", len(got), got, len(want), want)
	}
	for _, id := range want {
		if !got[id] {
			t.Fatalf("expected id %d to be deleted; got %v", id, got)
		}
	}
}

// TestSelectGFSToDelete_DailyTier 验证按天分层：每天仅保留最新一份，且只保留最近 N 天。
func TestSelectGFSToDelete_DailyTier(t *testing.T) {
	records := []model.BackupRecord{
		gfsRecord(5, gfsDay(2026, 3, 7, 12), false), // 今天，最新 → 保留
		gfsRecord(4, gfsDay(2026, 3, 7, 6), false),  // 今天，较早 → 删除（非当天代表）
		gfsRecord(3, gfsDay(2026, 3, 6, 12), false), // 昨天 → 保留
		gfsRecord(2, gfsDay(2026, 3, 5, 12), false), // 前天 → 超出 daily=2 → 删除
		gfsRecord(1, gfsDay(2026, 3, 4, 12), false), // 更早 → 删除
	}
	del := selectGFSToDelete(records, 2, 0, 0, 0)
	assertDeleted(t, del, 4, 2, 1)
}

// TestSelectGFSToDelete_TierUnion 验证多层级取并集：月度层级保留日度层级会删除的旧备份。
func TestSelectGFSToDelete_TierUnion(t *testing.T) {
	records := []model.BackupRecord{
		gfsRecord(3, gfsDay(2026, 3, 7, 12), false),  // 3 月（最新）
		gfsRecord(2, gfsDay(2026, 2, 15, 12), false), // 2 月
		gfsRecord(1, gfsDay(2026, 1, 15, 12), false), // 1 月
	}
	// daily=1 只留 ID3；monthly=2 留最近两个月（3 月=ID3、2 月=ID2）。并集={3,2}，删除 ID1。
	del := selectGFSToDelete(records, 1, 0, 2, 0)
	assertDeleted(t, del, 1)
}

// TestSelectGFSToDelete_SkipsLocked 验证锁定记录即使超出所有层级也永不删除。
func TestSelectGFSToDelete_SkipsLocked(t *testing.T) {
	records := []model.BackupRecord{
		gfsRecord(3, gfsDay(2026, 3, 7, 12), false),
		gfsRecord(2, gfsDay(2026, 3, 6, 12), false),
		gfsRecord(1, gfsDay(2020, 1, 1, 12), true), // 远超 daily=1 但已锁定 → 不删
	}
	del := selectGFSToDelete(records, 1, 0, 0, 0)
	assertDeleted(t, del, 2) // 仅 ID2 被删；ID1 锁定豁免，ID3 为当日代表
}

func TestGFSEnabled(t *testing.T) {
	if gfsEnabled(&model.BackupTask{}) {
		t.Fatal("empty GFS config should be disabled")
	}
	if !gfsEnabled(&model.BackupTask{KeepWeekly: 4}) {
		t.Fatal("KeepWeekly>0 should enable GFS")
	}
}

// TestSelectRecordsToDelete_SkipsLocked 验证保留锁定（法律保留）的记录永不被选中删除，
// 即使它既超过保留期、又超过 maxBackups 名额。
func TestSelectRecordsToDelete_SkipsLocked(t *testing.T) {
	now := time.Date(2026, 3, 7, 16, 0, 0, 0, time.UTC)
	completedNew := now.Add(-24 * time.Hour)
	completedOld := now.Add(-15 * 24 * time.Hour)
	records := []model.BackupRecord{
		{ID: 3, CompletedAt: &completedNew},
		{ID: 2, CompletedAt: &completedNew},
		{ID: 1, CompletedAt: &completedOld, Locked: true}, // 超期但锁定 → 不应删除
	}
	selected := selectRecordsToDelete(records, 7, 2, now)
	for _, r := range selected {
		if r.ID == 1 {
			t.Fatalf("locked record #1 must never be selected for deletion: %#v", selected)
		}
	}
	// 锁定记录不占 maxBackups 名额：未锁定仅 2 条，maxBackups=2 → 无超额删除，
	// 且无未锁定记录超期 → 选中集为空。
	if len(selected) != 0 {
		t.Fatalf("expected no deletions (locked excluded), got %#v", selected)
	}
}

func TestCleanupPreservesObjectsInUse(t *testing.T) {
	now := time.Now().UTC()
	repo := &fakeRecordRepository{busy: 1, records: []model.BackupRecord{
		{ID: 2, TaskID: 1, StoragePath: "records/2", CompletedAt: &now},
		{ID: 1, TaskID: 1, StoragePath: "records/1", CompletedAt: &now},
	}}
	provider := &fakeProvider{}
	result, err := NewService(repo).Cleanup(context.Background(), &model.BackupTask{ID: 1, MaxBackups: 1}, provider)
	if err != nil || result.DeletedRecords != 0 || len(provider.deleted) != 0 || len(repo.deleted) != 0 {
		t.Fatalf("cleaned a busy record: %+v %v", result, err)
	}
	if repo.claimed != 0 {
		t.Fatal("skipped record not released")
	}
	repo.busy, repo.claimed = 0, 1
	result, err = NewService(repo).Cleanup(context.Background(), &model.BackupTask{ID: 1, MaxBackups: 1}, provider)
	if err != nil || result.DeletedRecords != 0 || len(provider.deleted) != 0 || repo.claimed != 1 {
		t.Fatalf("concurrent claim ignored: %+v %v", result, err)
	}
}

func TestCleanupDeletesExpiredRecords(t *testing.T) {
	now := time.Date(2026, 3, 7, 16, 0, 0, 0, time.UTC)
	completedNew := now.Add(-24 * time.Hour)
	completedOld := now.Add(-15 * 24 * time.Hour)
	repo := &fakeRecordRepository{records: []model.BackupRecord{
		{ID: 3, TaskID: 1, StoragePath: "records/3", CompletedAt: &completedNew},
		{ID: 2, TaskID: 1, StoragePath: "records/2", CompletedAt: &completedNew},
		{ID: 1, TaskID: 1, StoragePath: "records/1", CompletedAt: &completedOld},
	}}
	provider := &fakeProvider{}
	service := NewService(repo)
	service.now = func() time.Time { return now }
	result, err := service.Cleanup(context.Background(), &model.BackupTask{ID: 1, RetentionDays: 7, MaxBackups: 2}, provider)
	if err != nil {
		t.Fatalf("Cleanup returned error: %v", err)
	}
	if result.DeletedRecords != 1 || result.DeletedObjects != 1 {
		t.Fatalf("unexpected cleanup result: %#v", result)
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != 1 {
		t.Fatalf("unexpected deleted records: %#v", repo.deleted)
	}
	if len(provider.deleted) != 1 || provider.deleted[0] != "records/1" {
		t.Fatalf("unexpected deleted objects: %#v", provider.deleted)
	}
}

func TestCleanupProvidersDeletesEverySuccessfulCopyBeforeRecord(t *testing.T) {
	now := time.Date(2026, 3, 7, 16, 0, 0, 0, time.UTC)
	completedNew := now.Add(-time.Hour)
	completedOld := now.Add(-24 * time.Hour)
	repo := &fakeRecordRepository{records: []model.BackupRecord{
		{ID: 2, TaskID: 1, StoragePath: "records/2", Status: model.BackupRecordStatusSuccess, CompletedAt: &completedNew},
		{
			ID: 1, TaskID: 1, StoragePath: "records/1", Status: model.BackupRecordStatusSuccess, CompletedAt: &completedOld,
			StorageUploadResults: `[{"storageTargetId":11,"status":"success","storagePath":"first/1"},{"storageTargetId":12,"status":"success","storagePath":"second/1"},{"storageTargetId":13,"status":"failed"}]`,
		},
	}}
	first := &fakeProvider{}
	second := &fakeProvider{}
	service := NewService(repo)
	service.now = func() time.Time { return now }

	result, err := service.CleanupProviders(context.Background(), &model.BackupTask{ID: 1, MaxBackups: 1}, map[uint]storage.StorageProvider{
		11: first,
		12: second,
	})
	if err != nil {
		t.Fatalf("CleanupProviders returned error: %v", err)
	}
	if result.DeletedRecords != 1 || result.DeletedObjects != 2 || len(result.Warnings) != 0 {
		t.Fatalf("unexpected cleanup result: %#v", result)
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != 1 {
		t.Fatalf("unexpected deleted records: %#v", repo.deleted)
	}
	if len(first.deleted) != 1 || first.deleted[0] != "first/1" {
		t.Fatalf("unexpected first-target deletes: %#v", first.deleted)
	}
	if len(second.deleted) != 1 || second.deleted[0] != "second/1" {
		t.Fatalf("unexpected second-target deletes: %#v", second.deleted)
	}
}

func TestCleanupProvidersKeepsRecordWhenCopyProviderIsUnavailable(t *testing.T) {
	now := time.Date(2026, 3, 7, 16, 0, 0, 0, time.UTC)
	completedNew := now.Add(-time.Hour)
	completedOld := now.Add(-24 * time.Hour)
	repo := &fakeRecordRepository{records: []model.BackupRecord{
		{ID: 2, TaskID: 1, StoragePath: "records/2", Status: model.BackupRecordStatusSuccess, CompletedAt: &completedNew},
		{
			ID: 1, TaskID: 1, StoragePath: "records/1", Status: model.BackupRecordStatusSuccess, CompletedAt: &completedOld,
			StorageUploadResults: `[{"storageTargetId":11,"status":"success","storagePath":"first/1"},{"storageTargetId":12,"status":"success","storagePath":"second/1"}]`,
		},
	}}
	first := &fakeProvider{}
	service := NewService(repo)

	result, err := service.CleanupProviders(context.Background(), &model.BackupTask{ID: 1, MaxBackups: 1}, map[uint]storage.StorageProvider{11: first})
	if err != nil {
		t.Fatalf("CleanupProviders returned error: %v", err)
	}
	if result.DeletedRecords != 0 || result.DeletedObjects != 0 || len(first.deleted) != 0 || len(result.Warnings) != 1 {
		t.Fatalf("deleted a copy despite missing provider: %#v", result)
	}
	if len(repo.deleted) != 0 {
		t.Fatalf("record must remain until all copies are deleted: %#v", repo.deleted)
	}
}

func TestCleanupDeletesPrimaryLast(t *testing.T) {
	now := time.Now().UTC()
	repo := &fakeRecordRepository{records: []model.BackupRecord{
		{ID: 2, StorageTargetID: 11, StoragePath: "new", CompletedAt: &now},
		{ID: 1, StorageTargetID: 11, StoragePath: "old", CompletedAt: &now, Status: "success",
			StorageUploadResults: `[{"storageTargetId":11,"status":"success"},{"storageTargetId":12,"status":"success"}]`},
	}}
	primary := &fakeProvider{}
	result, err := NewService(repo).CleanupProviders(context.Background(), &model.BackupTask{ID: 1, MaxBackups: 1}, map[uint]storage.StorageProvider{11: primary, 12: &fakeProvider{failKey: "old"}})
	if err != nil || len(result.Warnings) != 1 || len(primary.deleted) != 0 || len(repo.deleted) != 0 {
		t.Fatalf("primary removed while another object failed: %+v, %v", result, err)
	}
}

func TestCleanupLeavesAgentDiskAloneAfterMovingTaskToMaster(t *testing.T) {
	now := time.Now().UTC()
	repo := &fakeRecordRepository{records: []model.BackupRecord{
		{ID: 3, StorageTargetID: 11, StoragePath: "new", CompletedAt: &now},
		{ID: 2, NodeID: 4, StorageTargetID: 11, StoragePath: "agent", CompletedAt: &now},
		{ID: 1, NodeID: 4, StorageTargetID: 11, StoragePath: "relay", StorageTransferMode: storage.TransferModeMasterRelay, CompletedAt: &now},
	}}
	provider := &fakeProvider{}
	result, err := NewService(repo).CleanupProviders(context.Background(), &model.BackupTask{ID: 1, MaxBackups: 1}, map[uint]storage.StorageProvider{11: provider})
	if err != nil || len(result.Warnings) != 1 || len(provider.deleted) != 1 || provider.deleted[0] != "relay" || len(repo.deleted) != 1 || repo.deleted[0] != 1 {
		t.Fatalf("unexpected cleanup: %+v, %v, %v", result, provider.deleted, err)
	}
}

func TestSharedDifferentialProtectsItsBaseDuringPreviewAndCleanup(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-10 * 24 * time.Hour)
	store := &fakeRecordRepository{shared: map[uint]uint{2: 3}, records: []model.BackupRecord{
		{ID: 4, TaskID: 1, StoragePath: "recent", CompletedAt: &now},
		{ID: 3, TaskID: 1, StoragePath: "expired", CompletedAt: &old},
		{ID: 2, TaskID: 1, StoragePath: "shared", CompletedAt: &old, BackupKind: model.BackupKindDifferential, BaseRecordID: 1},
		{ID: 1, TaskID: 1, StoragePath: "base", CompletedAt: &old, BackupKind: model.BackupKindFull},
	}}
	service := NewService(store)
	provider := &fakeProvider{}
	task := &model.BackupTask{ID: 1, RetentionDays: 1}
	store.conflictErr = fmt.Errorf("unavailable")
	if _, err := service.Preview(t.Context(), task); err == nil {
		t.Fatal("preview ignored unavailable ownership")
	}
	if _, err := service.Cleanup(t.Context(), task, provider); err == nil || len(provider.deleted) > 0 {
		t.Fatalf("cleaned without ownership: %v", err)
	}
	store.conflictErr = nil
	preview, err := service.Preview(t.Context(), task)
	if err != nil || preview.Candidates != 1 || preview.ProtectedBases != 1 || preview.ProtectedShared != 1 || preview.OldestIDs[0] != 3 {
		t.Fatalf("unexpected preview: %+v %v", preview, err)
	}
	result, err := service.Cleanup(t.Context(), task, provider)
	if err != nil || result.DeletedRecords != 1 || len(result.Warnings) != 1 || len(provider.deleted) != 1 || provider.deleted[0] != "expired" {
		t.Fatalf("cleanup: %+v deleted %v err %v", result, provider.deleted, err)
	}
}
