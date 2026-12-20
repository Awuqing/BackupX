package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/model"
)

func newBackupRecordTestRepository(t *testing.T) *GormBackupRecordRepository {
	t.Helper()
	log, err := logger.New(config.LogConfig{Level: "error"})
	if err != nil {
		t.Fatalf("logger.New returned error: %v", err)
	}
	db, err := database.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "backupx.db")}, log)
	if err != nil {
		t.Fatalf("database.Open returned error: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB returned error: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	storageTarget := &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "{}", ConfigVersion: 1, LastTestStatus: "unknown"}
	if err := db.Create(storageTarget).Error; err != nil {
		t.Fatalf("seed storage target error: %v", err)
	}
	task := &model.BackupTask{Name: "website", Type: "file", Enabled: true, SourcePath: "/srv/www/site", StorageTargetID: storageTarget.ID, RetentionDays: 30, Compression: "gzip", MaxBackups: 10, LastStatus: "idle"}
	if err := db.Create(task).Error; err != nil {
		t.Fatalf("seed backup task error: %v", err)
	}
	return NewBackupRecordRepository(db)
}

func TestCompletionLogOnlyAppendsToExistingTerminalRecords(t *testing.T) {
	ctx := t.Context()
	repo := newBackupRecordTestRepository(t)
	record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: time.Now(), Status: "running"}
	if err := repo.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	if err := repo.AppendCompletionLog(ctx, record.ID, "premature"); err == nil {
		t.Fatal("appended completion log to a running backup")
	}
	record.Status, record.Manifest = "success", "files"
	if err := repo.Update(ctx, record); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.SetLocked(ctx, record.ID, true); err != nil || !ok {
		t.Fatalf("lock: %v", err)
	}
	for _, line := range []string{"rotation", "", "notification"} {
		if err := repo.AppendCompletionLog(ctx, record.ID, line); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := repo.FindByID(ctx, record.ID)
	if err != nil || stored == nil || !stored.Locked || stored.Manifest != "files" || stored.LogContent != "rotation\nnotification" {
		t.Fatalf("unexpected completion log or metadata: %+v %v", stored, err)
	}
	if err := repo.AppendCompletionLog(ctx, record.ID+1, "missing"); err == nil {
		t.Fatal("appended completion log to missing backup")
	}
}

func TestFinalizeRunningKeepsFirstTerminalResultAndLock(t *testing.T) {
	ctx := t.Context()
	repo := newBackupRecordTestRepository(t)
	start := time.Now().UTC()
	item := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: start, Status: "running"}
	if err := repo.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.FinalizeRunning(ctx, item); err == nil || ok {
		t.Fatal("incomplete result accepted")
	}
	if ok, err := repo.SetLocked(ctx, item.ID, true); err != nil || !ok {
		t.Fatalf("lock: %t %v", ok, err)
	}
	end := start.Add(time.Minute)
	item.Status, item.CompletedAt, item.Manifest = "success", &end, "original"
	item.TaskID = 2
	if ok, err := repo.FinalizeRunning(ctx, item); err != nil || ok {
		t.Fatalf("different task: %t %v", ok, err)
	}
	item.TaskID = 1
	if ok, err := repo.FinalizeRunning(ctx, item); err != nil || !ok {
		t.Fatalf("save: %t %v", ok, err)
	}
	item.Status, item.Manifest = "failed", ""
	if ok, err := repo.FinalizeRunning(ctx, item); err != nil || ok {
		t.Fatalf("late failure: %t %v", ok, err)
	}
	saved, err := repo.FindByID(ctx, item.ID)
	if err != nil || saved == nil || saved.Status != "success" || !saved.Locked || saved.Manifest != "original" {
		t.Fatalf("terminal state was lost: %+v %v", saved, err)
	}
}

func TestRecordLockSurvivesConcurrentUpload(t *testing.T) {
	ctx := context.Background()
	repo := newBackupRecordTestRepository(t)
	running := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: time.Now().UTC(), Status: "running"}
	if err := repo.Create(ctx, running); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.SetLocked(ctx, running.ID, true); err != nil || !ok {
		t.Fatalf("lock failed: %v", err)
	}
	running.Status, running.Manifest = "success", "restore metadata"
	if err := repo.Update(ctx, running); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.FindByID(ctx, running.ID)
	if err != nil || !stored.Locked || stored.Status != "success" || stored.Manifest != running.Manifest {
		t.Fatalf("concurrent save lost lock or manifest: %v", err)
	}
	if ok, err := repo.SetLocked(ctx, running.ID, false); err != nil || !ok {
		t.Fatalf("unlock failed: %v", err)
	}
	if err := repo.Delete(ctx, running.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(ctx, running); err == nil {
		t.Fatal("stale upload recreated deleted record")
	}
	if found, err := repo.SetLocked(ctx, running.ID, true); err != nil || found {
		t.Fatalf("missing record reported as locked: %v", err)
	}
}

func TestNodeRunsSinceSeparatesStatusAndSuccessfulBytes(t *testing.T) {
	repo := newBackupRecordTestRepository(t)
	ctx := context.Background()
	since := time.Now().UTC().Add(-time.Hour)
	for _, record := range []model.BackupRecord{
		{Status: "success", StartedAt: since.Add(-time.Minute), FileSize: 300, DurationSeconds: 60},
		{Status: "success", StartedAt: since, FileSize: 200, DurationSeconds: 20},
		{Status: "failed", StartedAt: since, FileSize: 100, DurationSeconds: 40},
		{Status: "running", StartedAt: since, DurationSeconds: 10},
		{NodeID: 7, Status: "failed", StartedAt: since, DurationSeconds: 40},
	} {
		record.TaskID = 1
		record.StorageTargetID = 1
		if err := repo.Create(ctx, &record); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.NodeRunsSince(ctx, since)
	if err != nil {
		t.Fatal(err)
	}
	byNode := map[uint]NodeRunTotals{}
	for _, row := range rows {
		byNode[row.NodeID] = row
	}
	if len(rows) != 2 || byNode[0] != (NodeRunTotals{Total: 3, Success: 1, Failed: 1, TotalBytes: 200, DurationSeconds: 20}) || byNode[7] != (NodeRunTotals{NodeID: 7, Total: 1, Failed: 1}) {
		t.Fatalf("unexpected node totals: %+v", rows)
	}
}

func TestBackupRecordRepositoryQueries(t *testing.T) {
	ctx := context.Background()
	repo := newBackupRecordTestRepository(t)
	now := time.Now().UTC()
	completedAt := now.Add(2 * time.Minute)
	record := &model.BackupRecord{
		TaskID:          1,
		StorageTargetID: 1,
		Status:          "success",
		FileName:        "website.tar.gz",
		FileSize:        1024,
		StoragePath:     "tasks/1/website.tar.gz",
		DurationSeconds: 120,
		LogContent:      "done",
		StartedAt:       now,
		CompletedAt:     &completedAt,
	}
	if err := repo.Create(ctx, record); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	stored, err := repo.FindByID(ctx, record.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	if stored == nil || stored.FileName != "website.tar.gz" {
		t.Fatalf("unexpected stored record: %#v", stored)
	}
	if stored.StorageTarget.Name != "local" {
		t.Fatalf("expected record storage target to be preloaded, got %#v", stored.StorageTarget)
	}
	listed, err := repo.List(ctx, BackupRecordListOptions{TaskID: &record.TaskID, Status: "success"})
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("expected one listed record, got %d", len(listed))
	}
	if listed[0].StorageTarget.Name != "local" {
		t.Fatalf("expected listed storage target to be preloaded, got %#v", listed[0].StorageTarget)
	}
	recent, err := repo.ListRecent(ctx, 5)
	if err != nil {
		t.Fatalf("ListRecent returned error: %v", err)
	}
	if len(recent) != 1 {
		t.Fatalf("expected one recent record, got %d", len(recent))
	}
	if recent[0].StorageTarget.Name != "local" {
		t.Fatalf("expected recent storage target to be preloaded, got %#v", recent[0].StorageTarget)
	}
	secondTarget := &model.StorageTarget{Name: "secondary", Type: "local_disk", Enabled: true, ConfigCiphertext: "{}", ConfigVersion: 1, LastTestStatus: "unknown"}
	if err := repo.db.Create(secondTarget).Error; err != nil {
		t.Fatalf("seed second storage target error: %v", err)
	}
	stored.StorageTargetID = secondTarget.ID
	if err := repo.Update(ctx, stored); err != nil {
		t.Fatalf("Update storage target ID returned error: %v", err)
	}
	updated, err := repo.FindByID(ctx, record.ID)
	if err != nil {
		t.Fatalf("FindByID after update returned error: %v", err)
	}
	if updated == nil || updated.StorageTargetID != secondTarget.ID || updated.StorageTarget.Name != "secondary" {
		t.Fatalf("expected updated storage target to remain %d, got %#v", secondTarget.ID, updated)
	}
	total, err := repo.Count(ctx)
	if err != nil {
		t.Fatalf("Count returned error: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected total count 1, got %d", total)
	}
	successCount, err := repo.CountSuccessSince(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("CountSuccessSince returned error: %v", err)
	}
	if successCount != 1 {
		t.Fatalf("expected success count 1, got %d", successCount)
	}
	timeline, err := repo.TimelineSince(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("TimelineSince returned error: %v", err)
	}
	if len(timeline) != 1 || timeline[0].Success != 1 {
		t.Fatalf("unexpected timeline: %#v", timeline)
	}
	usage, err := repo.StorageUsage(ctx)
	if err != nil {
		t.Fatalf("StorageUsage returned error: %v", err)
	}
	if len(usage) != 1 || usage[0].TotalSize != 1024 || usage[0].PrimaryBytes != 1024 {
		t.Fatalf("unexpected usage: %#v", usage)
	}
	if err := repo.Delete(ctx, record.ID); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
}

func TestBackupRecordsFilterByOriginalExecutionNode(t *testing.T) {
	repo := newBackupRecordTestRepository(t)
	ctx := context.Background()
	for _, row := range []struct {
		nodeID uint
		status string
	}{{0, "success"}, {7, "success"}, {7, "failed"}, {8, "success"}, {0, "failed"}} {
		item := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, NodeID: row.nodeID, Status: row.status, StartedAt: time.Now()}
		if err := repo.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
		if row.nodeID == 0 && row.status == "failed" {
			if err := repo.db.Model(item).UpdateColumn("node_id", nil).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := repo.db.Model(&model.BackupTask{}).Where("id = 1").UpdateColumn("node_id", 8).Error; err != nil {
		t.Fatal(err)
	}
	for _, nodeID := range []uint{7, 0} {
		opts := BackupRecordListOptions{NodeID: &nodeID, Limit: 1, SummaryOnly: true}
		counts, err := repo.CountByStatus(ctx, opts)
		if err != nil || counts["success"] != 1 || counts["failed"] != 1 {
			t.Fatalf("node %d: counts %v, err %v", nodeID, counts, err)
		}
		opts.Status = "success"
		items, err := repo.List(ctx, opts)
		if err != nil || len(items) != 1 || items[0].NodeID != nodeID || items[0].Status != "success" {
			t.Fatalf("node %d: unexpected rows %+v, err %v", nodeID, items, err)
		}
	}
}

func TestCountByStatusUsesFiltersWithoutPagination(t *testing.T) {
	repo := newBackupRecordTestRepository(t)
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i, status := range []string{"failed", "success", "failed", "success", "running"} {
		item := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: status, StartedAt: start.Add(time.Duration(i-1) * time.Hour)}
		if err := repo.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	counts, err := repo.CountByStatus(ctx, BackupRecordListOptions{DateFrom: &start, Limit: 1, Offset: 2})
	if err != nil || counts["success"] != 2 || counts["failed"] != 1 || counts["running"] != 1 {
		t.Fatalf("incorrect counts: %v, %v", counts, err)
	}
}

func TestPartialBackupFilterCountsMixedDirectWritesBeforePaging(t *testing.T) {
	repo, ctx := newBackupRecordTestRepository(t), t.Context()
	const mixed = `[{"status":"success","storageTargetId":1},{"status":"failed","storageTargetId":2}]`
	for _, row := range []struct{ status, results string }{
		{"success", mixed}, {"failed", mixed}, {"running", mixed}, {"success", ""},
		{"success", "broken"}, {"success", `null`}, {"success", `[null,"x",1]`},
		{"success", `{"a":{"status":"success"},"b":{"status":"failed"}}`},
		{"success", `[{"status":"failed"},{"status":"unknown"}]`},
		{"success", `[{"status":"success"},{"status":"success"}]`},
		{"success", mixed},
	} {
		if err := repo.Create(ctx, &model.BackupRecord{
			TaskID: 1, StorageTargetID: 1, StartedAt: time.Unix(1000, 0), Status: row.status,
			StorageUploadResults: row.results, LogContent: "no logs in summary", Manifest: "manifest",
		}); err != nil {
			t.Fatal(err)
		}
	}
	opt := BackupRecordListOptions{PartialOnly: true, SummaryOnly: true, Limit: 1, Offset: 1}
	counts, err := repo.CountByStatus(ctx, opt)
	if err != nil || len(counts) != 1 || counts["success"] != 2 {
		t.Fatalf("counts: %v %v", counts, err)
	}
	rows, err := repo.List(ctx, opt)
	if err != nil || len(rows) != 1 || rows[0].ID != 1 || rows[0].StorageUploadResults != mixed || rows[0].LogContent != "" || rows[0].Manifest != "" {
		t.Fatalf("partial rows: %+v %v", rows, err)
	}
	opt.Query = "missing"
	if counts, err := repo.CountByStatus(ctx, opt); err != nil || len(counts) != 0 {
		t.Fatalf("combined filters: %v %v", counts, err)
	}
}

func TestBackupRecordPreservesOriginalSourceDuringFinalization(t *testing.T) {
	repo := newBackupRecordTestRepository(t)
	ctx := t.Context()
	original := `{"type":"mongodb","dbName":"sales"}`
	started := time.Now().UTC()
	record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "running", SourceSnapshot: original, PlannedTargetIDs: "1,2", StartedAt: started}
	if err := repo.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	end := started.Add(time.Second)
	record.Status = "success"
	record.CompletedAt = &end
	record.SourceSnapshot = `{"type":"sqlite"}`
	record.PlannedTargetIDs = "3"
	record.TaskUpdatedAt = &end
	if ok, err := repo.FinalizeRunning(ctx, record); err != nil || !ok {
		t.Fatalf("finalize: %v %v", ok, err)
	}
	got, err := repo.FindByID(ctx, record.ID)
	if err != nil || got == nil || got.SourceSnapshot != original || got.PlannedTargetIDs != "1,2" || got.TaskUpdatedAt != nil || got.Status != "success" {
		t.Fatalf("creation metadata was replaced: %+v %v", got, err)
	}
}

func TestBackupRecordCreationChecksReviewedTaskRevision(t *testing.T) {
	repo := newBackupRecordTestRepository(t)
	ctx := t.Context()
	var task model.BackupTask
	if err := repo.db.First(&task, 1).Error; err != nil {
		t.Fatal(err)
	}
	newRecord := func() *model.BackupRecord {
		return &model.BackupRecord{
			TaskID: task.ID, TaskUpdatedAt: &task.UpdatedAt, StorageTargetID: 1, Status: "running", StartedAt: time.Now().UTC(),
		}
	}
	gone := newRecord()
	gone.NodeID = 10
	if err := repo.Create(ctx, gone); !errors.Is(err, ErrNodeMissing) {
		t.Fatalf("accepted missing execution node: %v", err)
	}
	if err := repo.Create(ctx, newRecord()); err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Model(&model.BackupTask{}).Where("id = ?", task.ID).Update("updated_at", task.UpdatedAt.Add(time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, newRecord()); !errors.Is(err, ErrBackupTaskChanged) {
		t.Fatalf("stale configuration: %v", err)
	}
	if count, err := repo.Count(ctx); err != nil || count != 1 {
		t.Fatalf("stale record persisted: %d %v", count, err)
	}
}
