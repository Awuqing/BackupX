package retention

import (
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestPreviewUsesCleanupPolicyWithoutClaimingOrDeletingRecords(t *testing.T) {
	now := time.Date(2026, 12, 19, 17, 0, 0, 0, time.UTC)
	old := now.Add(-10 * 24 * time.Hour)
	repo := &fakeRecordRepository{records: []model.BackupRecord{
		{ID: 5, CompletedAt: &now, BackupKind: model.BackupKindDifferential, BaseRecordID: 2},
		{ID: 4, CompletedAt: &now, BackupKind: model.BackupKindFull, FileSize: 27},
		{ID: 3, CompletedAt: &old, BackupKind: model.BackupKindFull, Locked: true},
		{ID: 2, CompletedAt: &old, BackupKind: model.BackupKindFull, FileSize: 40},
		{ID: 1, CompletedAt: &old, BackupKind: model.BackupKindFull, FileSize: 13},
	}}
	s := NewService(repo)
	s.now = func() time.Time { return now }
	for _, test := range []struct {
		task      model.BackupTask
		ids       []uint
		bytes     int64
		protected int
	}{
		{model.BackupTask{}, nil, 0, 0},
		{model.BackupTask{RetentionDays: 7}, []uint{1}, 13, 1},
		{model.BackupTask{MaxBackups: 1}, []uint{1, 4}, 40, 1},
		{model.BackupTask{MaxBackups: 10, KeepDaily: 1}, []uint{1, 4}, 40, 1},
	} {
		preview, err := s.Preview(t.Context(), &test.task)
		if err != nil || preview.Total != 5 || preview.Locked != 1 || preview.Candidates != len(test.ids) || preview.CandidateSize != test.bytes || preview.ProtectedBases != test.protected || len(preview.OldestIDs) != len(test.ids) {
			t.Fatalf("preview: %+v, %v", preview, err)
		}
		for i, id := range test.ids {
			if preview.OldestIDs[i] != id {
				t.Fatalf("expected oldest first: %v", preview.OldestIDs)
			}
		}
	}
	if repo.claimed != 0 || len(repo.deleted) != 0 {
		t.Fatal("preview modified backup records")
	}
}
