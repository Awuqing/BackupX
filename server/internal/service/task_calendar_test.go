package service

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func TestTaskCalendarRejectsInvalidRangesBeforeBuildingDates(t *testing.T) {
	for _, test := range []struct{ offset, days int }{
		{-1, 1}, {0, 0}, {0, -1}, {0, 8}, {22, 7}, {28, 1}, {math.MaxInt, 7}, {0, math.MaxInt},
	} {
		got, err := buildTaskCalendar(t.Context(), time.Now(), test.offset, test.days, nil, nil)
		if err == nil || got != nil {
			t.Errorf("offset=%d days=%d: got %v, err %v", test.offset, test.days, got, err)
		}
	}
}

func TestTaskCalendarSchedulesUseMasterDaysAndSeparateVerification(t *testing.T) {
	zone := time.FixedZone("Local", 8*3600)
	now := time.Date(2026, 1, 2, 22, 0, 5, 0, zone)
	tasks := []repository.CalendarTask{
		{ID: 4, Enabled: true, CronExpr: "CRON_TZ=UTC 5 0 14,16 * * *", MaintenanceWindows: "time=23:00-04:00",
			VerifyEnabled: true, VerifyCronExpr: "5 0 22 * * *"},
		{ID: 3, Enabled: true, VerifyEnabled: true, VerifyCronExpr: "@daily"},
		{ID: 2, Enabled: true, CronExpr: "5 0 22 * * *", VerifyCronExpr: "@daily"},
		{ID: 1, CronExpr: "@daily", VerifyEnabled: true, VerifyCronExpr: "@daily"},
		{ID: 5, Enabled: true},
	}
	got, err := buildTaskCalendar(t.Context(), now, 0, 2, tasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	midnight := time.Date(2026, 1, 3, 0, 0, 0, 0, zone)
	want := []CalendarEvent{
		{TaskID: 3, Kind: "verify", At: midnight},
		{TaskID: 4, Kind: "backup", At: midnight.Add(5 * time.Second)},
		{TaskID: 2, Kind: "backup", At: now.AddDate(0, 0, 1)},
		{TaskID: 4, Kind: "backup", At: now.AddDate(0, 0, 1), OutsideWindow: true},
		{TaskID: 4, Kind: "verify", At: now.AddDate(0, 0, 1)},
	}
	if !slices.Equal(got.Events, want) || !slices.Equal(got.Dates, []string{"2026-01-02", "2026-01-03"}) ||
		got.TimeZone != "UTC+08:00" || len(got.Tasks) != len(tasks) || got.Truncated || got.Issues == nil || len(got.Issues) > 0 {
		t.Fatalf("unexpected calendar: %+v", got)
	}
}

func TestTaskCalendarUsesEachSchedulerAnchorAcrossOffsets(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 4, 0, 0, time.FixedZone("master", -5*3600))
	tasks := []repository.CalendarTask{{ID: 1, Enabled: true, CronExpr: "TZ=UTC @every 5h", VerifyEnabled: true, VerifyCronExpr: "@every 3h"}}
	anchors := map[uint]TaskTriggers{1: {Backup: now.Add(17 * time.Second).UTC(), Verify: now.Add(-61 * time.Second).UTC()}}
	got, err := buildTaskCalendar(t.Context(), now, 27, 1, tasks, anchors)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Issues) != 0 || !slices.Equal(got.Dates, []string{"2027-01-06"}) {
		t.Fatalf("unexpected calendar: %+v", got)
	}
	for kind, interval := range map[string]time.Duration{"backup": 5 * time.Hour, "verify": 3 * time.Hour} {
		start := anchors[1].Backup
		if kind == "verify" {
			start = anchors[1].Verify
		}
		var want, actual []time.Time
		for at := start.In(now.Location()); at.Before(now.AddDate(0, 0, 28)); at = at.Add(interval) {
			if at.Format(time.DateOnly) == got.Dates[0] {
				want = append(want, at)
			}
		}
		for _, event := range got.Events {
			if event.Kind == kind {
				actual = append(actual, event.At)
			}
		}
		if !slices.Equal(actual, want) {
			t.Fatalf("%s times: %v, want %v", kind, actual, want)
		}
	}
}

func TestTaskCalendarDaylightSavingBoundaries(t *testing.T) {
	for _, tc := range []struct {
		zone, date string
		hours      int
	}{
		{"America/New_York", "2024-03-10", 23},
		{"America/New_York", "2024-11-03", 25},
		{"America/Santiago", "2024-09-08", 23},
		{"America/Havana", "2024-11-03", 25},
	} {
		t.Run(tc.zone+"/"+tc.date, func(t *testing.T) {
			zone, err := time.LoadLocation(tc.zone)
			if err != nil {
				t.Fatal(err)
			}
			noon, err := time.ParseInLocation("2006-01-02 15:04", tc.date+" 12:00", zone)
			if err != nil {
				t.Fatal(err)
			}
			tasks := []repository.CalendarTask{{ID: 1, Enabled: true, CronExpr: "* * * * *"}}
			got, err := buildTaskCalendar(t.Context(), noon.AddDate(0, 0, -1), 1, 1, tasks, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Events) != tc.hours*60 || got.Truncated || got.Dates[0] != tc.date || got.TimeZone != tc.zone {
				t.Fatalf("%v: %d events, truncated=%t", got.Dates, len(got.Events), got.Truncated)
			}
			for i, event := range got.Events {
				if event.At.Format(time.DateOnly) != tc.date || (i > 0 && event.At.Sub(got.Events[i-1].At) != time.Minute) {
					t.Fatalf("unexpected event #%d: %s", i, event.At)
				}
			}
		})
	}
}

func TestTaskCalendarReportsIssuesWithoutHidingOtherRules(t *testing.T) {
	now := time.Date(2026, 1, 2, 8, 0, 0, 0, time.UTC)
	tasks := []repository.CalendarTask{
		{ID: 1, Enabled: true, CronExpr: "TZ=UTC", VerifyEnabled: true, VerifyCronExpr: "0 12 30 2 *"},
		{ID: 2, Enabled: true, CronExpr: "@every 1s", VerifyEnabled: true, VerifyCronExpr: "@every 5m"},
		{ID: 3, Enabled: true, CronExpr: "@daily", MaintenanceWindows: "broken;time=09:00-17:00"},
	}
	got, err := buildTaskCalendar(t.Context(), now, 1, 1, tasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []CalendarIssue{
		{1, "backup", "invalidSchedule"}, {1, "verify", "invalidSchedule"},
		{2, "backup", "missingAnchor"}, {2, "verify", "missingAnchor"},
		{3, "backup", "invalidWindow"},
	}
	if got.Truncated || !slices.Equal(got.Issues, want) || len(got.Events) != 1 || !got.Events[0].OutsideWindow {
		t.Fatalf("unexpected calendar: %+v", got)
	}
}

func TestTaskCalendarLimitsPerRuleDayAndSharesGlobalBudget(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tasks := []repository.CalendarTask{
		{ID: 1, Enabled: true, CronExpr: "@every 1s", VerifyCronExpr: "* * * * * *"},
		{ID: 2, Enabled: true, CronExpr: "@daily"},
	}
	anchors := map[uint]TaskTriggers{1: {Backup: now.Add(time.Second)}}
	for _, verify := range []bool{false, true} {
		tasks[0].VerifyEnabled = verify
		got, err := buildTaskCalendar(t.Context(), now, 21, 7, tasks, anchors)
		if err != nil {
			t.Fatal(err)
		}
		want := []CalendarIssue{{1, "backup", "limit"}}
		total, perDay := 7*(calendarRuleDayLimit+1), calendarRuleDayLimit
		if verify {
			want = append(want, CalendarIssue{1, "verify", "limit"})
			total, perDay = calendarEventLimit, (calendarEventLimit-7)/14
		}
		if !got.Truncated || len(got.Events) != total || !slices.Equal(got.Issues, want) {
			t.Fatalf("verify=%t: %d events, issues=%v", verify, len(got.Events), got.Issues)
		}
		counts := map[string]int{}
		for _, event := range got.Events {
			key := event.Kind
			if event.TaskID == 2 {
				key = "daily"
			}
			counts[key+event.At.Format(time.DateOnly)]++
		}
		for _, date := range got.Dates {
			if counts["daily"+date] != 1 || counts["backup"+date] < perDay || (verify && counts["verify"+date] < perDay) {
				t.Fatalf("unfair allocation: %v", counts)
			}
		}
	}
}

func TestTaskCalendarCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := buildTaskCalendar(ctx, time.Now(), 0, 7, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled calendar: %v", err)
	}
}

func TestTaskCalendarManyRulesStillReportEachOmission(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tasks := make([]repository.CalendarTask, calendarEventLimit+2)
	for i := range tasks {
		tasks[i] = repository.CalendarTask{ID: uint(i + 1), Enabled: true, CronExpr: "@daily"}
	}
	got, err := buildTaskCalendar(t.Context(), now, 1, 1, tasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []CalendarIssue{{calendarEventLimit + 1, "backup", "limit"}, {calendarEventLimit + 2, "backup", "limit"}}
	if !got.Truncated || len(got.Events) != calendarEventLimit || len(got.Tasks) != len(tasks) || !slices.Equal(got.Issues, want) {
		t.Fatalf("large calendar: %d tasks, %d events, %d issues", len(got.Tasks), len(got.Events), len(got.Issues))
	}
}

func TestTaskCalendarPreviewUsesCopiesAndPreservesOtherAnchor(t *testing.T) {
	ctx := t.Context()
	svc, targets, tasks := newBackupTaskServiceForTest(t)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "test"}); err != nil {
		t.Fatal(err)
	}
	task := model.BackupTask{Name: "files", Type: "file", Enabled: true, StorageTargetID: 1,
		CronExpr: "@every 1h", VerifyEnabled: true, VerifyCronExpr: "@every 2h"}
	if err := tasks.Create(ctx, &task); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Truncate(time.Second)
	real := TaskTriggers{Backup: start.Add(11 * time.Minute), Verify: start.Add(23 * time.Minute)}
	scheduler := &backupTaskSchedulerStub{triggers: map[uint]TaskTriggers{task.ID: real}}
	svc.SetScheduler(scheduler)
	for _, kind := range []string{"backup", "verify"} {
		got, err := svc.PreviewCalendar(ctx, CalendarPreviewInput{TaskID: task.ID, Days: 2, Kind: kind, CronExpr: " @every 3h "})
		if err != nil {
			t.Fatal(err)
		}
		want := real
		backupExpr, verifyExpr := task.CronExpr, task.VerifyCronExpr
		if kind == "backup" {
			backupExpr, want.Backup = "@every 3h", got.GeneratedAt.Add(3*time.Hour)
		} else {
			verifyExpr, want.Verify = "@every 3h", got.GeneratedAt.Add(3*time.Hour)
		}
		if len(got.Tasks) != 1 || !got.Tasks[0].UpdatedAt.Equal(task.UpdatedAt) || got.Tasks[0].CronExpr != backupExpr || got.Tasks[0].VerifyCronExpr != verifyExpr {
			t.Fatalf("unexpected preview task: %+v", got.Tasks)
		}
		first := map[string]time.Time{}
		for _, event := range got.Events {
			if first[event.Kind].IsZero() {
				first[event.Kind] = event.At
			}
		}
		if len(got.Issues) != 0 || !first["backup"].Equal(want.Backup) || !first["verify"].Equal(want.Verify) {
			t.Fatalf("first preview events: %v, want %v, issues: %v", first, want, got.Issues)
		}
	}
	original, err := svc.Calendar(ctx, 0, 2, task.ID)
	if err != nil || len(original.Tasks) != 1 || !original.Tasks[0].UpdatedAt.Equal(task.UpdatedAt) ||
		original.Tasks[0].CronExpr != task.CronExpr || original.Tasks[0].VerifyCronExpr != task.VerifyCronExpr ||
		scheduler.triggers[task.ID] != real || len(scheduler.syncedTasks) != 0 || len(scheduler.removedIDs) != 0 {
		t.Fatalf("preview changed the saved task or scheduler: %+v, %v", original, err)
	}
}
