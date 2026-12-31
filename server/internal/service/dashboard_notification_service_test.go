package service

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/notify"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage/codec"
)

type fakeNotifier struct {
	typeName   string
	messages   []notify.Message
	lastConfig map[string]any
}

func (n *fakeNotifier) Type() string              { return n.typeName }
func (n *fakeNotifier) SensitiveFields() []string { return []string{"secret"} }
func (n *fakeNotifier) Validate(config map[string]any) error {
	if config["url"] == nil {
		return nil
	}
	return nil
}
func (n *fakeNotifier) Send(_ context.Context, config map[string]any, message notify.Message) error {
	n.lastConfig = config
	n.messages = append(n.messages, message)
	return nil
}

func newDashboardNotificationTestDeps(t *testing.T) (*DashboardService, *NotificationService, *fakeNotifier, repository.BackupTaskRepository, repository.BackupRecordRepository, repository.NotificationRepository) {
	t.Helper()
	db := newServiceTestDatabase(t)
	tasks := repository.NewBackupTaskRepository(db)
	records := repository.NewBackupRecordRepository(db)
	targets := repository.NewStorageTargetRepository(db)
	notifications := repository.NewNotificationRepository(db)
	if err := targets.Create(context.Background(), &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "ciphertext", ConfigVersion: 1, LastTestStatus: "unknown"}); err != nil {
		t.Fatalf("Create storage target returned error: %v", err)
	}
	fake := &fakeNotifier{typeName: "webhook"}
	registry := notify.NewRegistry(fake)
	cipher := codec.NewConfigCipher("notify-secret")
	dashboardService := NewDashboardService(tasks, records, targets)
	notificationService := NewNotificationService(notifications, registry, cipher)
	return dashboardService, notificationService, fake, tasks, records, notifications
}

func TestSLAComplianceUsesLastCompletedSuccessAndCreationTime(t *testing.T) {
	svc, _, _, tasks, records, _ := newDashboardNotificationTestDeps(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old, recent := now.Add(-36*time.Hour), now.Add(-time.Hour)
	for _, name := range []string{"healthy", "late", "never", "new", "disabled", "no-rpo"} {
		task := &model.BackupTask{Name: name, Type: "file", Enabled: true, StorageTargetID: 1, CreatedAt: old, SLAHoursRPO: 24}
		if name == "new" {
			task.CreatedAt = recent
		}
		if name == "no-rpo" {
			task.SLAHoursRPO = 0
		}
		if err := tasks.Create(ctx, task); err != nil {
			t.Fatal(err)
		}
		if name == "disabled" {
			task.Enabled = false
			if err := tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, record := range []model.BackupRecord{
		{TaskID: 1, Status: "success", CompletedAt: &recent},
		{TaskID: 1, Status: "success", CompletedAt: &old},
		{TaskID: 2, Status: "success", CompletedAt: &old},
		{TaskID: 2, Status: "failed", CompletedAt: &recent},
		{TaskID: 3, Status: "success"},
	} {
		record.StorageTargetID = 1
		record.StartedAt = old
		if err := records.Create(ctx, &record); err != nil {
			t.Fatal(err)
		}
	}
	result, err := svc.SLACompliance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if result.TotalTasksWithSLA != 4 || result.Compliant != 2 || result.Violated != 2 || result.CoverageRate != 0.5 {
		t.Fatalf("unexpected compliance: %+v", result)
	}
	violations := map[string]SLAViolation{}
	for _, item := range result.Violations {
		violations[item.TaskName] = item
	}
	last := violations["late"].LastSuccessAt
	if last == nil || !last.Equal(old) || !violations["never"].NeverSucceeded || violations["never"].HoursSinceLastSuccess < 35 {
		t.Fatalf("unexpected SLA details: %+v", violations)
	}
}

func TestDashboardServiceStats(t *testing.T) {
	dashboardService, _, _, tasks, records, _ := newDashboardNotificationTestDeps(t)
	ctx := context.Background()
	if err := tasks.Create(ctx, &model.BackupTask{Name: "site", Type: "file", Enabled: true, SourcePath: "/srv/site", StorageTargetID: 1, RetentionDays: 30, Compression: "gzip", MaxBackups: 10, LastStatus: "success"}); err != nil {
		t.Fatalf("Create task returned error: %v", err)
	}
	startedAt := time.Now().UTC().Add(-time.Hour)
	completedAt := time.Now().UTC()
	if err := records.Create(ctx, &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", FileName: "site.tar.gz", FileSize: 2048, StoragePath: "site/2026/03/07/site.tar.gz", DurationSeconds: 30, StartedAt: startedAt, CompletedAt: &completedAt}); err != nil {
		t.Fatalf("Create record returned error: %v", err)
	}
	stats, err := dashboardService.Stats(ctx)
	if err != nil {
		t.Fatalf("Stats returned error: %v", err)
	}
	if stats.TotalTasks != 1 || stats.TotalRecords != 1 || stats.TotalBackupBytes != 2048 {
		t.Fatalf("unexpected stats: %#v", stats)
	}
	if len(stats.RecentRecords) != 1 || len(stats.StorageUsage) != 1 {
		t.Fatalf("expected recent records and storage usage, got %#v", stats)
	}
	for _, record := range []*model.BackupRecord{
		{TaskID: 1, StorageTargetID: 1, Status: "failed", FileSize: 5000, StartedAt: startedAt},
		{TaskID: 1, StorageTargetID: 1, Status: "success", FileSize: 60, StartedAt: startedAt, StorageUploadResults: `[{"storageTargetId":2,"status":"success"}]`},
	} {
		if err := records.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	stats, err = dashboardService.Stats(ctx)
	if err != nil || stats.TotalBackupBytes != 2108 || len(stats.StorageUsage) != 2 || stats.StorageUsage[1].TotalSize != 60 {
		t.Fatalf("unexpected totals with failures and extra writes: %+v %v", stats, err)
	}
}

func TestDashboardSuccessRateUsesOnlyCompletedRuns(t *testing.T) {
	dashboard, _, _, _, records, _ := newDashboardNotificationTestDeps(t)
	ctx := context.Background()
	for i, step := range []struct {
		status string
		age    time.Duration
		want   float64
	}{
		{"running", time.Hour, 0},
		{"success", time.Hour, 1},
		{"failed", 31 * 24 * time.Hour, 1},
		{"failed", time.Hour, 0.5},
	} {
		record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: step.status, StartedAt: time.Now().UTC().Add(-step.age)}
		if err := records.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
		stats, err := dashboard.Stats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if stats.SuccessRate != step.want || stats.TotalRecords != int64(i+1) {
			t.Fatalf("after %s: success rate %v, total %v", step.status, stats.SuccessRate, stats.TotalRecords)
		}
	}
}

func TestNotificationServiceCreateAndDispatch(t *testing.T) {
	_, notificationService, fake, _, _, notifications := newDashboardNotificationTestDeps(t)
	ctx := context.Background()
	created, err := notificationService.Create(ctx, NotificationUpsertInput{Name: "ops", Type: "webhook", Enabled: true, OnSuccess: true, OnFailure: true, Config: map[string]any{"url": "https://example.invalid", "secret": "top-secret"}})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if len(created.MaskedFields) != 1 || created.MaskedFields[0] != "secret" {
		t.Fatalf("unexpected masked fields: %#v", created.MaskedFields)
	}
	item, err := notifications.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	if item == nil || item.ConfigCiphertext == "" {
		t.Fatalf("expected encrypted notification config")
	}
	if err := notificationService.NotifyBackupResult(ctx, BackupExecutionNotification{Task: &model.BackupTask{Name: "site"}, Record: &model.BackupRecord{ID: 1, Status: "success", StartedAt: time.Now().UTC()}, Error: nil}); err != nil {
		t.Fatalf("NotifyBackupResult returned error: %v", err)
	}
	if len(fake.messages) != 1 {
		t.Fatalf("expected one notification message, got %d", len(fake.messages))
	}
}

func TestBackupRecordPageFiltersCountsAndStableOrdering(t *testing.T) {
	_, _, _, tasks, records, _ := newDashboardNotificationTestDeps(t)
	ctx := context.Background()
	task := model.BackupTask{Name: "site", Type: "file", Enabled: true, StorageTargetID: 1}
	if err := tasks.Create(ctx, &task); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1).Add(-time.Nanosecond)
	for i, status := range []string{"success", "failed", "success", "success", "running", "success", "success"} {
		record := model.BackupRecord{TaskID: task.ID, StorageTargetID: 1, Status: status, Locked: i != 3, FileName: "DB_1%.tar", Checksum: "abcdef", LogContent: "not in summary", StartedAt: start}
		switch i {
		case 4:
			record.FileName = "DBx1B.tar"
		case 5:
			record.StartedAt = end.Add(time.Nanosecond)
		case 6:
			record.BackupKind = model.BackupKindDifferential
		}
		if err := records.Create(ctx, &record); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewBackupRecordService(records, nil, nil)
	locked := true
	target := uint(1)
	filter := BackupRecordListInput{TaskID: &task.ID, StorageTargetID: &target, Status: "success", Locked: &locked, BackupKind: "full", Query: "db_1%", DateFrom: &start, DateTo: &end}
	first, err := svc.Page(ctx, filter, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if first.Total != 2 || first.Counts["failed"] != 1 || first.Counts["running"] != 0 || len(first.Items) != 1 || first.Items[0].ID != 3 || first.Items[0].TaskName != "site" || first.Items[0].StorageTargetName != "local" {
		t.Fatalf("unexpected first page: %#v", first)
	}
	last, err := svc.Page(ctx, filter, 999, 1)
	if err != nil || last.Page != 2 || len(last.Items) != 1 || last.Items[0].ID != 1 {
		t.Fatalf("last page: %#v, %v", last, err)
	}
	locked = false
	filter.Query = "ABCDEF"
	unlocked, err := svc.Page(ctx, filter, 1, 10)
	if err != nil || unlocked.Total != 1 || unlocked.Items[0].ID != 4 {
		t.Fatalf("unlocked: %#v, %v", unlocked, err)
	}
}

func TestCalendarTimelineFillsQuietDaysAndExcludesOtherDates(t *testing.T) {
	svc, _, _, tasks, records, _ := newDashboardNotificationTestDeps(t)
	ctx := context.Background()
	if err := tasks.Create(ctx, &model.BackupTask{Name: "db", StorageTargetID: 1, Type: "file", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, day := range []int{-3, -2, 0, 1} {
		if err := records.Create(ctx, &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StartedAt: today.AddDate(0, 0, day), Status: "success"}); err != nil {
			t.Fatal(err)
		}
	}
	series, err := svc.CalendarTimeline(ctx, 3)
	if err != nil || len(series) != 3 || series[0].Success != 1 || series[1].Total != 0 || series[2].Success != 1 || series[1].Date != today.AddDate(0, 0, -1).Format(time.DateOnly) {
		t.Fatalf("unexpected calendar timeline: %#v, %v", series, err)
	}
	for _, n := range []int{0, -1, 367} {
		if _, err := svc.CalendarTimeline(ctx, n); err == nil {
			t.Fatalf("accepted %d days", n)
		}
	}
}
