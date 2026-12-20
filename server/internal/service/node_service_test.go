package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func openNodeServiceDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "ns.db")),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	closeTestDatabase(t, db)
	if err := db.AutoMigrate(&model.Node{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.AutoMigrate(&model.AgentCommand{}); err != nil {
		t.Fatalf("migrate agent commands: %v", err)
	}
	return db
}

func TestBatchCreateNodes(t *testing.T) {
	db := openNodeServiceDB(t)
	svc := NewNodeService(repository.NewNodeRepository(db), "test")
	ctx := context.Background()

	items, err := svc.BatchCreate(ctx, []string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3, got %d", len(items))
	}
	for _, it := range items {
		if it.ID == 0 || it.Name == "" {
			t.Errorf("invalid item %+v", it)
		}
	}
}

func TestBatchCreateRejectsDuplicatesAgainstDB(t *testing.T) {
	db := openNodeServiceDB(t)
	svc := NewNodeService(repository.NewNodeRepository(db), "test")
	ctx := context.Background()

	if _, err := svc.Create(ctx, NodeCreateInput{Name: "a"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	_, err := svc.BatchCreate(ctx, []string{"a", "b"})
	if err == nil {
		t.Fatalf("expected error on duplicate with existing")
	}
}

func TestBatchCreateRejectsIntraBatchDuplicates(t *testing.T) {
	db := openNodeServiceDB(t)
	svc := NewNodeService(repository.NewNodeRepository(db), "test")
	_, err := svc.BatchCreate(context.Background(), []string{"x", "x"})
	if err == nil {
		t.Fatalf("expected error on intra-batch duplicate")
	}
}

func TestBatchCreateLimitEnforced(t *testing.T) {
	db := openNodeServiceDB(t)
	svc := NewNodeService(repository.NewNodeRepository(db), "test")
	names := make([]string, 51)
	for i := range names {
		names[i] = "n" + string(rune('A'+i))
	}
	_, err := svc.BatchCreate(context.Background(), names)
	if err == nil {
		t.Fatalf("expected error on >50 batch")
	}
}

func TestBatchCreateSkipsEmptyLines(t *testing.T) {
	db := openNodeServiceDB(t)
	svc := NewNodeService(repository.NewNodeRepository(db), "test")
	items, err := svc.BatchCreate(context.Background(), []string{"a", "  ", "", "b"})
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 (a,b), got %d", len(items))
	}
}

func TestRotateToken(t *testing.T) {
	db := openNodeServiceDB(t)
	repo := repository.NewNodeRepository(db)
	svc := NewNodeService(repo, "test")
	ctx := context.Background()

	_, err := svc.Create(ctx, NodeCreateInput{Name: "rot"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var node model.Node
	db.First(&node, "name = ?", "rot")
	oldTok := node.Token

	newTok, err := svc.RotateToken(ctx, node.ID, false)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if newTok == oldTok || len(newTok) != 64 {
		t.Fatalf("invalid new token: %s", newTok)
	}

	// 旧 token 仍可查（24h 内）
	found, _ := repo.FindByToken(ctx, oldTok)
	if found == nil || found.ID != node.ID {
		t.Fatalf("old token should still work via prev_token fallback")
	}
	found2, _ := repo.FindByToken(ctx, newTok)
	if found2 == nil || found2.ID != node.ID {
		t.Fatalf("new token should work")
	}

	db.First(&node, node.ID)
	if node.PrevTokenExpires == nil {
		t.Fatalf("prev_token_expires not set")
	}
	diff := node.PrevTokenExpires.Sub(time.Now().UTC())
	if diff < 23*time.Hour || diff > 25*time.Hour {
		t.Fatalf("prev_token_expires out of range: %v", diff)
	}
}

func TestRotateTokenRejectsLocal(t *testing.T) {
	db := openNodeServiceDB(t)
	repo := repository.NewNodeRepository(db)
	svc := NewNodeService(repo, "test")
	ctx := context.Background()

	if err := svc.EnsureLocalNode(ctx); err != nil {
		t.Fatalf("ensure local: %v", err)
	}
	local, _ := repo.FindLocal(ctx)
	if _, err := svc.RotateToken(ctx, local.ID, false); err == nil {
		t.Fatalf("expected error rotating local node")
	}
}

func TestRotateTokenNotFound(t *testing.T) {
	db := openNodeServiceDB(t)
	svc := NewNodeService(repository.NewNodeRepository(db), "test")
	if _, err := svc.RotateToken(context.Background(), 9999, false); err == nil {
		t.Fatalf("expected not found error")
	}
}

func TestNodeServiceListIncludesQueueHealthSummary(t *testing.T) {
	db := openNodeServiceDB(t)
	nodeRepo := repository.NewNodeRepository(db)
	cmdRepo := repository.NewAgentCommandRepository(db)
	svc := NewNodeService(nodeRepo, "test")
	svc.SetAgentCommandRepository(cmdRepo)
	ctx := context.Background()
	node := &model.Node{
		Name:     "edge-a",
		Token:    "edge-token",
		Status:   model.NodeStatusOnline,
		IsLocal:  false,
		LastSeen: time.Now().UTC(),
	}
	if err := nodeRepo.Create(ctx, node); err != nil {
		t.Fatalf("Create node returned error: %v", err)
	}
	old := time.Now().UTC().Add(-time.Minute)
	if err := cmdRepo.Create(ctx, &model.AgentCommand{NodeID: node.ID, Type: model.AgentCommandTypeRunTask, Status: model.AgentCommandStatusPending, CreatedAt: old}); err != nil {
		t.Fatalf("Create pending command returned error: %v", err)
	}
	completedAt := time.Now().UTC()
	if err := cmdRepo.Create(ctx, &model.AgentCommand{NodeID: node.ID, Type: model.AgentCommandTypeRunTask, Status: model.AgentCommandStatusTimeout, ErrorMessage: "agent timeout", CompletedAt: &completedAt}); err != nil {
		t.Fatalf("Create timeout command returned error: %v", err)
	}

	items, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected one node, got %#v", items)
	}
	got := items[0]
	if got.Queue.Pending != 1 || got.Queue.Depth != 1 || got.Queue.Timeouts != 1 || got.Queue.RecentFailures != 1 {
		t.Fatalf("unexpected queue summary: %#v", got.Queue)
	}
	if got.Health != "degraded" || got.LastError != "agent timeout" {
		t.Fatalf("expected terminal command errors to degrade healthy node, got %#v", got)
	}
	if got.Queue.OldestActiveAt == nil || got.Queue.OldestActiveAgeS <= 0 {
		t.Fatalf("expected oldest active metadata, got %#v", got.Queue)
	}
}

type unavailableNodeQueue struct {
	repository.AgentCommandRepository
}

func (unavailableNodeQueue) NodeQueueSummaries(context.Context) (map[uint]repository.AgentCommandQueueSummary, error) {
	return nil, context.DeadlineExceeded
}

func TestNodeListReportsQueueFailureSeparatelyFromConnectionAndVersion(t *testing.T) {
	online := time.Now().UTC()
	svc := NewNodeService(&nodeRepoStub{nodes: []model.Node{
		{ID: 1, Status: "online", AgentVer: "v2.6.0", LastSeen: online},
		{ID: 2, Status: "online", AgentVer: "v2.5.9", LastSeen: online.Add(-time.Hour)},
		{ID: 3, Status: "online", AgentVer: "", LastSeen: online},
	}}, "v2.6.3")
	svc.SetAgentCommandRepository(unavailableNodeQueue{})
	items, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || !items[0].QueueUnavailable || items[0].Health != "unknown" || items[0].Status != "online" || items[1].Health != "offline" {
		t.Fatalf("invalid queue fallback: %+v", items)
	}
	if items[0].VersionStatus != "current" || items[1].VersionStatus != "outdated" || items[2].VersionStatus != "unknown" {
		t.Fatalf("invalid version status: %+v", items)
	}
}

func TestNodeHealthRecoversFromOldErrorsWithoutLosingHistory(t *testing.T) {
	ctx := context.Background()
	db := openNodeServiceDB(t)
	nodes := repository.NewNodeRepository(db)
	cmds := repository.NewAgentCommandRepository(db)
	svc := NewNodeService(nodes, "v2.6.0")
	svc.SetAgentCommandRepository(cmds)
	now := time.Now().UTC()
	node := &model.Node{Name: "worker", Token: "fixture", Status: "online", LastSeen: now}
	if err := nodes.Create(ctx, node); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-25 * time.Hour)
	if err := cmds.Create(ctx, &model.AgentCommand{NodeID: node.ID, Type: "run_task", Status: "timeout", CompletedAt: &old, ErrorMessage: "previous outage"}); err != nil {
		t.Fatal(err)
	}
	item, err := svc.Get(ctx, node.ID)
	if err != nil || item.Health != "healthy" || item.Queue.RecentFailures != 0 || item.Queue.Timeouts != 1 || item.LastError != "previous outage" {
		t.Fatalf("old failure still degrades online node or history missing: %+v, %v", item, err)
	}
	if err := cmds.Create(ctx, &model.AgentCommand{NodeID: node.ID, Type: "run_task", Status: "failed", CompletedAt: &now}); err != nil {
		t.Fatal(err)
	}
	item, err = svc.Get(ctx, node.ID)
	if err != nil || item.Health != "degraded" || item.Queue.RecentFailures != 1 || item.Queue.Timeouts != 1 {
		t.Fatalf("recent failure without message missing: %+v, %v", item, err)
	}
}

func TestNodeNameRulesForCreateBatchAndEdit(t *testing.T) {
	ctx := context.Background()
	nodes := repository.NewNodeRepository(openNodeServiceDB(t))
	svc := NewNodeService(nodes, "test")
	if _, err := svc.Create(ctx, NodeCreateInput{Name: "  主节点  "}); err != nil {
		t.Fatal(err)
	}
	items, err := svc.BatchCreate(ctx, []string{strings.Repeat("中", 128)})
	if err != nil || len(items) != 1 {
		t.Fatalf("unicode batch: %v", err)
	}
	for _, name := range []string{"  ", "prod\nmain", "archive\x00copy", "a\u2028b", strings.Repeat("中", 129)} {
		if _, err := svc.Create(ctx, NodeCreateInput{Name: name}); err == nil {
			t.Fatal("invalid single node created")
		}
		if _, err := svc.BatchCreate(ctx, []string{name}); err == nil {
			t.Fatal("invalid batch created")
		}
		if _, err := svc.Update(ctx, items[0].ID, NodeUpdateInput{Name: name}); err == nil {
			t.Fatal("invalid node edit accepted")
		}
	}
	if _, err := svc.BatchCreate(ctx, []string{"主节点"}); err == nil {
		t.Fatal("untrimmed name was persisted")
	}
}

func TestRotateTokenImmediateClearsBothEarlierCredentials(t *testing.T) {
	ctx := context.Background()
	nodes := repository.NewNodeRepository(openNodeServiceDB(t))
	svc := NewNodeService(nodes, "test")
	edge := &model.Node{Name: "edge", Token: "initial"}
	if err := nodes.Create(ctx, edge); err != nil {
		t.Fatal(err)
	}
	before, err := svc.RotateToken(ctx, edge.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	next, err := svc.RotateToken(ctx, edge.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{edge.Token, before} {
		if node, err := nodes.FindByToken(ctx, token); err != nil || node != nil {
			t.Fatalf("retired credential still accepted, err=%v", err)
		}
	}
	current, err := nodes.FindByToken(ctx, next)
	if err != nil || current == nil || current.ID != edge.ID || current.PrevToken != "" || current.PrevTokenExpires != nil {
		t.Fatalf("failed replacing remote credential, err=%v", err)
	}
}
