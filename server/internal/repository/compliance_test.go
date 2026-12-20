package repository

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestComplianceSnapshotScopesCountsAndLatestEvidence(t *testing.T) {
	r := newBackupTaskTestRepository(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 3, 18, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -7)
	task := &model.BackupTask{Name: "snapshot", Type: "file", Enabled: true, Encrypt: true, StorageTargetID: 1, SLAHoursRPO: 24, NodePoolTag: "edge"}
	if err := r.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	add := func(status string, started time.Time, completed *time.Time, size int64) uint {
		t.Helper()
		record := model.BackupRecord{TaskID: task.ID, StorageTargetID: 1, StartedAt: started, CompletedAt: completed, Status: status, FileSize: size}
		if err := r.db.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
		return record.ID
	}
	records := NewBackupRecordRepository(r.db)
	read := func() ComplianceSnapshot {
		t.Helper()
		rows, err := r.ListComplianceSnapshots(ctx, since, now)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.TaskID == task.ID {
				id, err := records.LatestSuccessID(ctx, task.ID, now)
				if err != nil || id != row.LastSuccessID {
					t.Fatalf("verification would pick #%d, report shows #%d: %v", id, row.LastSuccessID, err)
				}
				return row
			}
		}
		t.Fatal("missing task")
		return ComplianceSnapshot{}
	}
	if row := read(); row.LastStatus != "none" || row.LastRunAt != nil || row.TotalRuns != 0 || !row.Encrypted || row.SLAHoursRPO != 24 {
		t.Fatalf("empty: %+v", row)
	}
	old := since.Add(-time.Hour)
	previous := add("success", old, nil, 8)
	check := &model.VerificationRecord{TaskID: task.ID, BackupRecordID: previous, Status: "success", Mode: "quick", StartedAt: since}
	if err := r.db.Create(check).Error; err != nil {
		t.Fatal(err)
	}
	if row := read(); row.TotalRuns != 0 || row.LastSuccessAt == nil || !row.LastSuccessAt.Equal(old) || row.VerificationID != check.ID {
		t.Fatalf("out of window: %+v", row)
	}
	finish := now.Add(-time.Hour)
	current := add("success", since, &finish, 12)
	add("success", since.Add(time.Hour), nil, 10)
	add("failed", now, nil, 0)
	last := add("running", now, nil, 0)
	add("success", now.Add(time.Hour), nil, 0)
	if row := read(); row.VerificationID != 0 || row.TotalRuns != 4 || row.Successes != 2 || row.Failures != 1 || row.LastRecordID != last || row.LastSuccessID != current || !row.LastSuccessAt.Equal(finish) || row.ProtectedBytes != 12 || row.NodePoolTag != "edge" {
		t.Fatalf("snapshot: %+v", row)
	}
	for _, status := range []string{"success", "failed"} {
		check := model.VerificationRecord{TaskID: task.ID, BackupRecordID: current, Status: status, Mode: "deep", StartedAt: now}
		if err := r.db.Create(&check).Error; err != nil {
			t.Fatal(err)
		}
		if row := read(); row.VerificationID != check.ID || row.VerificationMode != "deep" || row.VerificationStatus != status {
			t.Fatalf("latest check: %+v", row)
		}
	}
	latest := add("success", since, &finish, 24)
	if row := read(); row.LastSuccessID != latest || row.VerificationID != 0 {
		t.Fatalf("tie should prefer newest ID without carrying over verification: %+v", row)
	}
}
