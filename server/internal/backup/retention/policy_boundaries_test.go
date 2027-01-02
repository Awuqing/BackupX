package retention

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/storage"
)

func TestRetentionUsesISOWeekYearAndStartFallback(t *testing.T) {
	// Jan 1 and Dec 31 can belong to the same ISO week in the preceding year.
	records := []model.BackupRecord{
		gfsRecord(1, gfsDay(2020, 12, 27, 1), false),
		gfsRecord(2, gfsDay(2020, 12, 31, 2), false),
		{ID: 3, StartedAt: gfsDay(2021, 1, 1, 1)},
		gfsRecord(4, gfsDay(2021, 1, 4, 1), false),
		gfsRecord(5, gfsDay(2021, 1, 5, 1), true),
	}
	assertDeleted(t, selectGFSToDelete(records, 0, 2, 0, 0), 1, 2)
	assertDeleted(t, selectGFSToDelete(records, 0, 0, 0, 2), 1, 3)
}

type retentionFaultStore struct {
	*fakeRecordRepository
	fault string
}

func (r *retentionFaultStore) ListSuccessfulByTask(ctx context.Context, id uint) ([]model.BackupRecord, error) {
	if r.fault == "list" {
		return nil, os.ErrPermission
	}
	return r.fakeRecordRepository.ListSuccessfulByTask(ctx, id)
}
func (r *retentionFaultStore) CanRemove(ctx context.Context, id uint) (bool, error) {
	if r.fault == "busy check" {
		return false, os.ErrPermission
	}
	return r.fakeRecordRepository.CanRemove(ctx, id)
}
func (r *retentionFaultStore) CountDependentDifferentials(ctx context.Context, id uint) (int64, error) {
	if r.fault == "dependencies" {
		return 0, os.ErrPermission
	}
	if r.fault == "dependent" {
		return 1, nil
	}
	return r.fakeRecordRepository.CountDependentDifferentials(ctx, id)
}

func TestRetentionRechecksRecordAndReleasesClaim(t *testing.T) {
	ctx := t.Context()
	task := &model.BackupTask{ID: 1, MaxBackups: 1}
	for _, mode := range []string{"list", "busy check", "dependencies", "dependent", "locations", "remote failure"} {
		t.Run(mode, func(t *testing.T) {
			repo := &retentionFaultStore{&fakeRecordRepository{records: []model.BackupRecord{
				{ID: 2, TaskID: 1, StoragePath: "records/2"},
				{ID: 1, TaskID: 1, StorageTargetID: 7, StoragePath: "records/1", BackupKind: model.BackupKindFull},
			}}, mode}
			if mode == "locations" {
				repo.records[1].StorageUploadResults = "{"
			}
			service := NewService(repo)
			calls := 0
			remove := func(r *model.BackupRecord, objects []model.BackupObject) error {
				calls++
				if repo.claimed != r.ID || len(objects) != 1 || objects[0].StorageTargetID != 7 {
					t.Fatalf("invalid claim or objects %d: %v", repo.claimed, objects)
				}
				return os.ErrPermission
			}
			result, err := service.CleanupRecords(ctx, task, remove)
			if mode == "list" {
				if !errors.Is(err, os.ErrPermission) || result != nil {
					t.Fatalf("list failure: %v, %v", result, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if result.DeletedRecords != 0 || result.DeletedObjects != 0 || repo.claimed != 0 || len(repo.deleted) != 0 {
				t.Fatalf("record or claim changed: %+v, %+v", result, repo)
			}
			if (mode == "remote failure") != (calls == 1) || (mode != "dependent") != (len(result.Warnings) == 1) {
				t.Fatalf("warnings %+v, remove called %d times", result.Warnings, calls)
			}
		})
	}
}

type retentionCleanupProvider struct {
	fakeProvider
	failList bool
	dirs     []string
}

func (p *retentionCleanupProvider) List(ctx context.Context, prefix string) ([]storage.ObjectInfo, error) {
	if p.failList {
		return nil, os.ErrPermission
	}
	return p.fakeProvider.List(ctx, prefix)
}
func (p *retentionCleanupProvider) RemoveEmptyDirs(_ context.Context, prefix string) error {
	p.dirs = append(p.dirs, prefix)
	return os.ErrPermission
}

func TestRetentionReportsPartialCleanupWithoutLosingAccounting(t *testing.T) {
	ctx := t.Context()
	task := &model.BackupTask{ID: 1, MaxBackups: 1}
	repo := &fakeRecordRepository{records: []model.BackupRecord{
		{ID: 3, StoragePath: "latest/current"},
		{ID: 2, StoragePath: "daily/b", StorageTargetID: 1, BackupKind: model.BackupKindRepository},
		{ID: 1, StoragePath: "daily/a", StorageTargetID: 1, BackupKind: model.BackupKindRepository},
	}, deleteErrs: map[uint]error{1: os.ErrPermission}}
	service := NewService(repo)
	if _, err := service.Cleanup(ctx, nil, nil); err == nil {
		t.Fatal("accepted nil task")
	}
	if _, err := service.CleanupRecords(ctx, task, nil); err == nil {
		t.Fatal("accepted nil callback")
	}
	for _, badList := range []bool{false, true} {
		provider := &retentionCleanupProvider{failList: badList}
		result, err := service.Cleanup(ctx, task, provider)
		if err != nil {
			t.Fatal(err)
		}
		wantWarnings := 2
		if badList {
			wantWarnings++
		}
		if result.DeletedRecords != 1 || result.DeletedObjects != 2 || len(result.Warnings) != wantWarnings || !slices.Equal(provider.dirs, []string{"daily"}) {
			t.Fatalf("cleanup %+v, dirs %v", result, provider.dirs)
		}
	}
}
