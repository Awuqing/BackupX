package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"backupx/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func openTestNodeDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nodes.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql database: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Node{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestFindByTokenFallsBackToPrevToken(t *testing.T) {
	db := openTestNodeDB(t)
	repo := NewNodeRepository(db)
	ctx := context.Background()

	future := time.Now().UTC().Add(24 * time.Hour)
	node := &model.Node{
		Name: "test", Token: "new-token",
		PrevToken: "old-token", PrevTokenExpires: &future,
	}
	if err := repo.Create(ctx, node); err != nil {
		t.Fatalf("create: %v", err)
	}

	// 新 token 能查到
	got, err := repo.FindByToken(ctx, "new-token")
	if err != nil || got == nil || got.ID != node.ID {
		t.Fatalf("new token lookup failed: err=%v got=%v", err, got)
	}

	// 旧 token 也能查到（未过期）
	got, err = repo.FindByToken(ctx, "old-token")
	if err != nil || got == nil || got.ID != node.ID {
		t.Fatalf("prev_token lookup failed: err=%v got=%v", err, got)
	}
}

func TestFindByTokenRejectsExpiredPrevToken(t *testing.T) {
	db := openTestNodeDB(t)
	repo := NewNodeRepository(db)
	ctx := context.Background()

	past := time.Now().UTC().Add(-1 * time.Hour)
	node := &model.Node{
		Name: "test", Token: "new-token",
		PrevToken: "stale", PrevTokenExpires: &past,
	}
	if err := repo.Create(ctx, node); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := repo.FindByToken(ctx, "stale")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if got != nil {
		t.Fatalf("expected stale prev_token rejected, got %v", got)
	}
}

func TestNodeSettingsHeartbeatAndRotationAreIndependent(t *testing.T) {
	ctx := context.Background()
	db := openTestNodeDB(t)
	if err := db.AutoMigrate(&model.BackupTask{}, &model.BackupRecord{}, &model.RestoreRecord{}, &model.AgentCommand{}); err != nil {
		t.Fatal(err)
	}
	repo := NewNodeRepository(db)
	node := &model.Node{Name: "edge", Token: "before", Labels: "a", MaxConcurrent: 3, BandwidthLimit: "1M"}
	if err := repo.Create(ctx, node); err != nil {
		t.Fatal(err)
	}
	heartbeat, settings := *node, *node
	expires := time.Now().UTC().Add(time.Hour)
	if ok, err := repo.RotateToken(ctx, node.ID, "before", "after", expires); err != nil || !ok {
		t.Fatalf("rotation: %v", err)
	}
	settings.Name, settings.Labels, settings.MaxConcurrent, settings.BandwidthLimit = "renamed", "", 0, ""
	if err := repo.UpdateSettings(ctx, &settings); err != nil {
		t.Fatal(err)
	}
	heartbeat.Hostname, heartbeat.Status, heartbeat.AgentVer, heartbeat.LastSeen = "edge-01", "online", "v2.6", time.Now().UTC()
	if err := repo.UpdateHeartbeat(ctx, &heartbeat); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.RotateToken(ctx, node.ID, "before", "late", expires); err != nil || ok {
		t.Fatalf("stale rotation: %v", err)
	}
	current, err := repo.FindByID(ctx, node.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Token != "after" || current.PrevToken != "before" || current.Name != "renamed" || current.Labels != "" || current.MaxConcurrent != 0 || current.BandwidthLimit != "" || current.Hostname != "edge-01" || current.Status != "online" || current.AgentVer != "v2.6" {
		t.Fatal("node writes clobbered another change")
	}
	if deleted, err := repo.DeleteIfUnused(ctx, node.ID, current.Name); err != nil || !deleted {
		t.Fatalf("delete unused node: %t, %v", deleted, err)
	}
	if err := repo.UpdateHeartbeat(ctx, &heartbeat); err == nil {
		t.Fatal("stale heartbeat recreated deleted node")
	}
}
