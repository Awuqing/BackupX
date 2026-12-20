package service

import (
	"context"
	"encoding/base64"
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

func openInstallTokenTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "it.db")),
		&gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	closeTestDatabase(t, db)
	if err := db.AutoMigrate(&model.AgentInstallToken{}, &model.Node{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestInstallTokenServiceCreateAndConsume(t *testing.T) {
	db := openInstallTokenTestDB(t)
	repo := repository.NewAgentInstallTokenRepository(db)
	nodeRepo := repository.NewNodeRepository(db)

	node := &model.Node{Name: "n1", Token: "agent-token"}
	if err := nodeRepo.Create(context.Background(), node); err != nil {
		t.Fatalf("create node: %v", err)
	}

	svc := NewInstallTokenService(repo, nodeRepo)
	created, err := svc.Create(context.Background(), InstallTokenInput{
		NodeID:       node.ID,
		Mode:         model.InstallModeSystemd,
		Arch:         model.InstallArchAuto,
		AgentVersion: "v1.7.0",
		DownloadSrc:  model.InstallSourceGitHub,
		TTLSeconds:   900,
		CreatedByID:  1,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Token == "" || created.ExpiresAt.Before(time.Now().UTC()) {
		t.Fatalf("invalid token: %+v", created)
	}

	consumed, err := svc.Consume(context.Background(), created.Token)
	if err != nil {
		t.Fatalf("consume: %v", err)
	}
	if consumed == nil || consumed.Node.ID != node.ID {
		t.Fatalf("expected consumed token for node, got %+v", consumed)
	}

	again, err := svc.Consume(context.Background(), created.Token)
	if err != nil {
		t.Fatalf("second consume err: %v", err)
	}
	if again != nil {
		t.Fatalf("expected nil on second consume")
	}
}

func TestInstallTokenServicePeekDoesNotConsume(t *testing.T) {
	db := openInstallTokenTestDB(t)
	repo := repository.NewAgentInstallTokenRepository(db)
	nodeRepo := repository.NewNodeRepository(db)
	node := &model.Node{Name: "n2", Token: "tok2"}
	_ = nodeRepo.Create(context.Background(), node)

	svc := NewInstallTokenService(repo, nodeRepo)
	out, err := svc.Create(context.Background(), InstallTokenInput{
		NodeID: node.ID, Mode: "docker", Arch: "auto",
		AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 300, CreatedByID: 1,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Peek 两次都应成功（不消费）
	for i := 0; i < 2; i++ {
		rec, err := svc.Peek(context.Background(), out.Token)
		if err != nil {
			t.Fatalf("peek %d: %v", i, err)
		}
		if rec == nil || rec.Mode != "docker" {
			t.Fatalf("peek %d bad: %+v", i, rec)
		}
	}

	// 之后仍可消费
	consumed, _ := svc.Consume(context.Background(), out.Token)
	if consumed == nil {
		t.Fatalf("consume after peek failed")
	}
}

func TestInstallTokenServiceValidatesInput(t *testing.T) {
	db := openInstallTokenTestDB(t)
	nodeRepo := repository.NewNodeRepository(db)
	node := &model.Node{Name: "valid", Token: "t"}
	_ = nodeRepo.Create(context.Background(), node)

	svc := NewInstallTokenService(repository.NewAgentInstallTokenRepository(db), nodeRepo)
	cases := []struct {
		name string
		in   InstallTokenInput
	}{
		{"bad mode", InstallTokenInput{NodeID: node.ID, Mode: "xxx", Arch: "auto", AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 300, CreatedByID: 1}},
		{"bad arch", InstallTokenInput{NodeID: node.ID, Mode: "systemd", Arch: "risc", AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 300, CreatedByID: 1}},
		{"bad source", InstallTokenInput{NodeID: node.ID, Mode: "systemd", Arch: "auto", AgentVersion: "v1", DownloadSrc: "bogus", TTLSeconds: 300, CreatedByID: 1}},
		{"bad ttl low", InstallTokenInput{NodeID: node.ID, Mode: "systemd", Arch: "auto", AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 10, CreatedByID: 1}},
		{"bad ttl high", InstallTokenInput{NodeID: node.ID, Mode: "systemd", Arch: "auto", AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 999999, CreatedByID: 1}},
		{"missing version", InstallTokenInput{NodeID: node.ID, Mode: "systemd", Arch: "auto", AgentVersion: "", DownloadSrc: "github", TTLSeconds: 300, CreatedByID: 1}},
		{"missing node id", InstallTokenInput{NodeID: 0, Mode: "systemd", Arch: "auto", AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 300, CreatedByID: 1}},
		{"node not exists", InstallTokenInput{NodeID: 999, Mode: "systemd", Arch: "auto", AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 300, CreatedByID: 1}},
	}
	for _, tc := range cases {
		if _, err := svc.Create(context.Background(), tc.in); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func TestInstallTokenServiceRejectsInvalidAgentVersionBeforeCreate(t *testing.T) {
	db := openInstallTokenTestDB(t)
	nodeRepo := repository.NewNodeRepository(db)
	node := &model.Node{Name: "invalid-version", Token: "feedface"}
	if err := nodeRepo.Create(context.Background(), node); err != nil {
		t.Fatalf("create node: %v", err)
	}
	tokenRepo := repository.NewAgentInstallTokenRepository(db)
	svc := NewInstallTokenService(tokenRepo, nodeRepo)

	_, err := svc.Create(context.Background(), InstallTokenInput{
		NodeID:       node.ID,
		Mode:         model.InstallModeSystemd,
		Arch:         model.InstallArchAuto,
		AgentVersion: "v1 && rm -rf /",
		DownloadSrc:  model.InstallSourceGitHub,
		TTLSeconds:   900,
		CreatedByID:  1,
	})
	if err == nil {
		t.Fatalf("expected invalid version error")
	}
	count, err := tokenRepo.CountCreatedSince(context.Background(), node.ID, time.Now().UTC().Add(-time.Hour))
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("invalid request created %d token records", count)
	}
}

func TestInstallTokenServiceCreateCommandBuildsURLsAndScript(t *testing.T) {
	db := openInstallTokenTestDB(t)
	nodeRepo := repository.NewNodeRepository(db)
	node := &model.Node{
		Name:  "command-node",
		Token: "deadbeefcafebabe0123456789abcdef0123456789abcdef0123456789abcdef",
	}
	if err := nodeRepo.Create(context.Background(), node); err != nil {
		t.Fatalf("create node: %v", err)
	}
	tokenRepo := repository.NewAgentInstallTokenRepository(db)
	svc := NewInstallTokenService(tokenRepo, nodeRepo)

	out, err := svc.CreateCommand(context.Background(), InstallCommandInput{
		InstallTokenInput: InstallTokenInput{
			NodeID:         node.ID,
			Mode:           model.InstallModeDocker,
			Arch:           model.InstallArchAuto,
			AgentVersion:   "v1.7.0",
			DownloadSrc:    model.InstallSourceGitHub,
			TTLSeconds:     900,
			CreatedByID:    1,
			AgentMasterURL: "http://127.0.0.1:18340",
			ProxyURL:       "socks5h://127.0.0.1:1080",
			CACertFile:     "/etc/pki/internal-ca.pem",
		},
		MasterURL: "https://public.example.com/base",
	})
	if err != nil {
		t.Fatalf("create command: %v", err)
	}
	if out.Token == "" || out.ScriptBase64 == "" {
		t.Fatalf("missing token or script: %+v", out)
	}
	if out.URL != "http://127.0.0.1:18340/api/install/"+out.Token {
		t.Fatalf("bad url: %s", out.URL)
	}
	if out.FallbackURL != "http://127.0.0.1:18340/install/"+out.Token {
		t.Fatalf("bad fallback url: %s", out.FallbackURL)
	}
	if out.ComposeURL != "http://127.0.0.1:18340/api/install/"+out.Token+"/compose.yml" {
		t.Fatalf("bad compose url: %s", out.ComposeURL)
	}
	script, err := base64.StdEncoding.DecodeString(out.ScriptBase64)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`MASTER_URL="http://127.0.0.1:18340"`,
		`PROXY_URL="socks5h://127.0.0.1:1080"`,
		`CA_CERT_FILE="/etc/pki/internal-ca.pem"`,
	} {
		if !strings.Contains(string(script), want) {
			t.Fatalf("script missing %q", want)
		}
	}
}

func TestInstallTokenServiceRejectsUnsafeConnectionBeforeCreate(t *testing.T) {
	db := openInstallTokenTestDB(t)
	nodeRepo := repository.NewNodeRepository(db)
	node := &model.Node{Name: "restricted", Token: "deadbeefcafebabe0123456789abcdef0123456789abcdef0123456789abcdef"}
	if err := nodeRepo.Create(context.Background(), node); err != nil {
		t.Fatal(err)
	}
	tokenRepo := repository.NewAgentInstallTokenRepository(db)
	svc := NewInstallTokenService(tokenRepo, nodeRepo)
	_, err := svc.CreateCommand(context.Background(), InstallCommandInput{
		InstallTokenInput: InstallTokenInput{
			NodeID: node.ID, Mode: model.InstallModeSystemd, Arch: model.InstallArchAuto,
			AgentVersion: "v2.4.0", DownloadSrc: model.InstallSourceGitHub, TTLSeconds: 900,
			ProxyURL: "http://user:pass@proxy.example.com",
		},
		MasterURL: "https://public.example.com",
	})
	if err == nil {
		t.Fatal("expected proxy credentials to be rejected")
	}
	count, countErr := tokenRepo.CountCreatedSince(context.Background(), node.ID, time.Now().UTC().Add(-time.Hour))
	if countErr != nil || count != 0 {
		t.Fatalf("invalid connection created token records: count=%d err=%v", count, countErr)
	}

	_, err = svc.CreateCommand(context.Background(), InstallCommandInput{
		InstallTokenInput: InstallTokenInput{
			NodeID: node.ID, Mode: model.InstallModeSystemd, Arch: model.InstallArchAuto,
			AgentVersion: "v2.4.0", DownloadSrc: model.InstallSourceGitHub, TTLSeconds: 900,
			AgentMasterURL: "https://master.internal",
		},
		MasterURL: "http://public.example.com/$unsafe",
	})
	if err == nil {
		t.Fatal("expected unsafe public delivery URL to be rejected")
	}
}

func TestInstallTokenServiceRateLimit(t *testing.T) {
	db := openInstallTokenTestDB(t)
	nodeRepo := repository.NewNodeRepository(db)
	node := &model.Node{Name: "rl", Token: "rl"}
	_ = nodeRepo.Create(context.Background(), node)

	svc := NewInstallTokenService(repository.NewAgentInstallTokenRepository(db), nodeRepo)
	base := InstallTokenInput{
		NodeID: node.ID, Mode: "systemd", Arch: "auto",
		AgentVersion: "v1", DownloadSrc: "github", TTLSeconds: 300, CreatedByID: 1,
	}
	// 前 5 次成功
	for i := 0; i < 5; i++ {
		if _, err := svc.Create(context.Background(), base); err != nil {
			t.Fatalf("iter %d: %v", i, err)
		}
	}
	// 第 6 次应被限流
	_, err := svc.Create(context.Background(), base)
	if err == nil {
		t.Fatalf("expected rate limit error")
	}
}

func TestInstallTokenRequiresCurrentRemoteCredential(t *testing.T) {
	ctx := context.Background()
	db := openInstallTokenTestDB(t)
	nodes := repository.NewNodeRepository(db)
	tokens := repository.NewAgentInstallTokenRepository(db)
	svc := NewInstallTokenService(tokens, nodes)
	node := &model.Node{Name: "worker", Token: "initial"}
	local := &model.Node{Name: "master", IsLocal: true, Token: "master-only"}
	if err := nodes.BatchCreate(ctx, []*model.Node{node, local}); err != nil {
		t.Fatal(err)
	}
	in := InstallTokenInput{NodeID: local.ID, Mode: "docker", Arch: "auto", AgentVersion: "v2.6.0", DownloadSrc: "github", TTLSeconds: 900}
	if _, err := svc.Create(ctx, in); err == nil {
		t.Fatal("issued a remote installer for the local node")
	}
	in.NodeID = node.ID
	old, err := svc.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if old.Record.NodeTokenHash == "" || old.Record.NodeTokenHash == node.Token {
		t.Fatal("missing or plaintext binding")
	}
	legacy := *old.Record
	legacy.ID, legacy.Token, legacy.NodeTokenHash = 0, "legacy", ""
	if err := tokens.Create(ctx, &legacy); err != nil {
		t.Fatal(err)
	}
	assertGone := func(token string) {
		t.Helper()
		if peek, err := svc.Peek(ctx, token); err != nil || peek != nil {
			t.Fatalf("invalid install link passed compose preflight, err=%v", err)
		}
		if result, err := svc.Consume(ctx, token); err != nil || result != nil {
			t.Fatalf("invalid link returned credentials, err=%v", err)
		}
	}
	assertGone(legacy.Token)
	if ok, err := nodes.RotateToken(ctx, node.ID, node.Token, "rotated", time.Now().Add(time.Hour)); err != nil || !ok {
		t.Fatalf("rotate: %v", err)
	}
	assertGone(old.Token)
	next, err := svc.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := svc.Consume(ctx, next.Token); err != nil || result == nil || result.Node.Token != "rotated" {
		t.Fatalf("fresh link failed, err=%v", err)
	}
}
