package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestAuditListAndExportShareScopeAndStableOrdering(t *testing.T) {
	repo := NewAuditLogRepository(newBackupTaskTestRepository(t).db)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 15, 30, 15, 0, time.UTC)
	row := model.AuditLog{Category: "backup_verify", Action: "manual_run", Username: "operator", ClientIP: "2001:db8::6", TargetType: "backup_record", TargetID: "9", Detail: "billing_30%", CreatedAt: now}
	seed := func(item model.AuditLog) uint {
		t.Helper()
		if err := repo.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	first := seed(row)
	last := seed(row)
	changed := row
	changed.TargetType = "backup_task"
	seed(changed)
	changed = row
	changed.ClientIP = "192.0.2.1"
	seed(changed)
	changed = row
	changed.Detail = "billing-300"
	seed(changed)
	changed = row
	changed.CreatedAt = now.Add(time.Second)
	seed(changed)
	opts := AuditLogListOptions{Category: row.Category, ClientIP: row.ClientIP, TargetType: row.TargetType, TargetID: "9", Username: row.Username, Action: row.Action, Keyword: "BILLING_30%", DateFrom: &now, DateTo: &now, Limit: 1, Offset: 1}
	page, err := repo.List(ctx, opts)
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != first {
		t.Fatalf("page: %+v %v", page, err)
	}
	all, err := repo.ListAll(ctx, opts)
	if err != nil || len(all) != 2 || all[0].ID != last || all[1].ID != first {
		t.Fatalf("export: %+v %v", all, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.List(cancelled, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("ignored cancellation: %v", err)
	}
}
