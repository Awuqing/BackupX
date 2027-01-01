package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestAgentInstallLookupDistinguishesConsumedAndExpired(t *testing.T) {
	db := newBackupTaskTestRepository(t).db
	repo := NewAgentInstallTokenRepository(db)
	ctx := t.Context()
	if row, err := repo.FindByToken(ctx, "missing"); err != nil || row != nil {
		t.Fatalf("unknown token: %v, %v", row, err)
	}
	now := time.Now().UTC()
	for _, item := range []model.AgentInstallToken{
		{Token: "offline-test-expired", NodeID: 1, ExpiresAt: now.Add(-time.Hour)},
		{Token: "offline-test-active", NodeID: 1, ExpiresAt: now.Add(time.Hour)},
	} {
		if err := repo.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	const active = "offline-test-active"
	// 模拟持久化消费时间失败，事务回滚后可以重新领取。
	if err := db.Exec("CREATE TRIGGER reject_consumption BEFORE UPDATE ON agent_install_tokens BEGIN SELECT RAISE(ABORT, 'unavailable'); END").Error; err != nil {
		t.Fatal(err)
	}
	if row, err := repo.ConsumeByToken(ctx, active); err == nil || row != nil {
		t.Fatalf("failed consumption returned a token: %v, %v", row, err)
	}
	if err := db.Exec("DROP TRIGGER reject_consumption").Error; err != nil {
		t.Fatal(err)
	}
	if row, err := repo.FindValidByToken(ctx, active); err != nil || row == nil || row.ConsumedAt != nil {
		t.Fatalf("claim was lost: %v, %v", row, err)
	}
	if row, err := repo.ConsumeByToken(ctx, active); err != nil || row == nil || row.ConsumedAt == nil {
		t.Fatalf("claim failed: %v, %v", row, err)
	}
	for _, key := range []string{"offline-test-expired", active} {
		if row, err := repo.FindByToken(ctx, key); err != nil || row == nil || row.NodeID != 1 {
			t.Fatalf("missing historical information: %v, %v", row, err)
		}
		if row, err := repo.FindValidByToken(ctx, key); err != nil || row != nil {
			t.Fatalf("inactive token was returned: %v, %v", row, err)
		}
	}
}

func TestAgentStalenessUsesStrictThresholdAndRemoteNodes(t *testing.T) {
	db := newBackupTaskTestRepository(t).db
	nodes, commands := NewNodeRepository(db), NewAgentCommandRepository(db)
	ctx := t.Context()
	cutoff := time.Now().UTC().Truncate(time.Second)
	stale := cutoff.Add(-time.Second)
	fixtures := []*model.Node{
		{Name: "fixture-late", Token: "fixture-1", Status: model.NodeStatusOnline, LastSeen: stale},
		{Name: "fixture-current", Token: "fixture-2", Status: model.NodeStatusOnline, LastSeen: cutoff},
		{Name: "fixture-local", Token: "fixture-3", Status: model.NodeStatusOnline, LastSeen: stale, IsLocal: true},
	}
	if err := nodes.BatchCreate(ctx, fixtures); err != nil {
		t.Fatal(err)
	}
	if err := nodes.BatchCreate(ctx, []*model.Node{{Name: "rolled-back", Token: "fixture-4"}, {Name: fixtures[0].Name, Token: "fixture-5"}}); err == nil {
		t.Fatal("accepted a duplicate node in the batch")
	}
	if row, err := nodes.FindByToken(ctx, "fixture-4"); err != nil || row != nil {
		t.Fatalf("partial batch retained: %+v, %v", row, err)
	}
	if n, err := nodes.MarkStaleOffline(ctx, cutoff); err != nil || n != 1 {
		t.Fatalf("offline nodes: %d, %v", n, err)
	}
	for i, node := range fixtures {
		got, err := nodes.FindByID(ctx, node.ID)
		if err != nil || got == nil || (got.Status == model.NodeStatusOffline) != (i == 0) {
			t.Fatalf("node %d: %v, %v", i, got, err)
		}
	}
	for i, ts := range []time.Time{cutoff, stale, stale} {
		cmd := model.AgentCommand{NodeID: fixtures[i].ID, Status: model.AgentCommandStatusDispatched, DispatchedAt: &ts}
		if i == 2 {
			cmd.Status = model.AgentCommandStatusPending
		}
		if err := db.Create(&cmd).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := commands.ListStaleDispatched(ctx, cutoff)
	if err != nil || len(got) != 1 || got[0].NodeID != fixtures[1].ID {
		t.Fatalf("stale dispatches: %+v %v", got, err)
	}
}

func TestCancelledAgentQueriesDoNotImplyIdleNodes(t *testing.T) {
	db := newBackupTaskTestRepository(t).db
	nodes, commands := NewNodeRepository(db), NewAgentCommandRepository(db)
	tokens := NewAgentInstallTokenRepository(db)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check := func(_ any, err error) {
		t.Helper()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation: %v", err)
		}
	}
	check(tokens.FindByToken(ctx, "fixture"))
	check(tokens.FindValidByToken(ctx, "fixture"))
	check(nodes.List(ctx))
	check(nodes.FindByID(ctx, 1))
	check(nodes.FindByToken(ctx, "fixture"))
	check(nodes.FindLocal(ctx))
	if err := nodes.UpdateHeartbeat(ctx, &model.Node{ID: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("heartbeat: %v", err)
	}
	now := time.Now()
	check(nodes.MarkStaleOffline(ctx, now))
	check(commands.ListStaleDispatched(ctx, now))
	check(commands.ListStaleActive(ctx, now))
	check(commands.ListPendingByNode(ctx, 1))
	check(commands.NodeQueueSummaries(ctx))
	check(commands.MarkStaleTimeout(ctx, now))
	check(commands.ClaimPending(ctx, 1))
	check(commands.CompleteDispatched(ctx, &model.AgentCommand{ID: 1, NodeID: 1}))
}
