package service

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func newApiKeyTestService(t *testing.T) *ApiKeyService {
	t.Helper()
	log, err := logger.New(config.LogConfig{Level: "error"})
	if err != nil {
		t.Fatalf("logger.New: %v", err)
	}
	db, err := database.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "backupx.db")}, log)
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	closeTestDatabase(t, db)
	return NewApiKeyService(repository.NewApiKeyRepository(db))
}

func TestApiKeyService_CreateAndAuthenticate(t *testing.T) {
	svc := newApiKeyTestService(t)
	ctx := context.Background()

	result, err := svc.Create(ctx, "tester", ApiKeyCreateInput{
		Name:     "ci",
		Role:     model.UserRoleOperator,
		TTLHours: 0,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(result.PlainKey, ApiKeyPrefix) {
		t.Fatalf("expected plain key with prefix %s, got %s", ApiKeyPrefix, result.PlainKey)
	}
	if result.ApiKey.Role != model.UserRoleOperator {
		t.Fatalf("role not preserved")
	}

	subject, role, err := svc.Authenticate(ctx, result.PlainKey)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if role != model.UserRoleOperator {
		t.Fatalf("expected operator role, got %s", role)
	}
	if !strings.HasPrefix(subject, "api_key:") {
		t.Fatalf("expected subject to start with api_key:, got %s", subject)
	}
}

func TestApiKeyStreamFollowsAccessChanges(t *testing.T) {
	ctx := t.Context()
	s := newApiKeyTestService(t)
	created, err := s.Create(ctx, "admin", ApiKeyCreateInput{Name: "reports:night", Role: "viewer"})
	if err != nil {
		t.Fatal(err)
	}
	subject, role, err := s.Authenticate(ctx, created.PlainKey)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		if active, err := s.StreamActive(ctx, subject, role); active != want || err != nil {
			t.Fatalf("active %v: %v", active, err)
		}
	}
	check(true)
	if err := s.ToggleDisabled(ctx, created.ApiKey.ID, true); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := s.Revoke(ctx, created.ApiKey.ID); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestApiKeyService_AuthenticateRejectsInvalid(t *testing.T) {
	svc := newApiKeyTestService(t)
	ctx := context.Background()

	// 格式错误（无 bax_ 前缀）
	if _, _, err := svc.Authenticate(ctx, "invalid-without-prefix"); err == nil {
		t.Fatalf("expected error for missing prefix")
	}
	// 格式正确但不存在
	if _, _, err := svc.Authenticate(ctx, "bax_"+strings.Repeat("0", 48)); err == nil {
		t.Fatalf("expected error for unknown key")
	}
}

func TestApiKeyService_AuthenticateRejectsExpired(t *testing.T) {
	svc := newApiKeyTestService(t)
	ctx := context.Background()

	result, err := svc.Create(ctx, "tester", ApiKeyCreateInput{
		Name:     "ci-expired",
		Role:     model.UserRoleViewer,
		TTLHours: 1,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// 手动把 expiresAt 设到过去
	key, err := svc.repo.FindByID(ctx, result.ApiKey.ID)
	if err != nil || key == nil {
		t.Fatalf("read key: %v", err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	key.ExpiresAt = &past
	if err := svc.repo.Update(ctx, key); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, _, err := svc.Authenticate(ctx, result.PlainKey); err == nil {
		t.Fatalf("expected error for expired key")
	}
	if err := svc.ToggleDisabled(ctx, key.ID, false); err == nil {
		t.Fatal("enabled expired key")
	}
}

func TestApiKeyServicePreservesLifecycle(t *testing.T) {
	svc := newApiKeyTestService(t)
	ctx := t.Context()
	for _, hours := range []int{-1, 87601} {
		if _, err := svc.Create(ctx, "admin", ApiKeyCreateInput{Name: "worker", Role: "viewer", TTLHours: hours}); err == nil {
			t.Fatal("invalid duration accepted")
		}
	}
	item, err := svc.Create(ctx, "admin", ApiKeyCreateInput{Name: "worker", Role: "viewer", TTLHours: 87600})
	if err != nil {
		t.Fatal(err)
	}
	id := item.ApiKey.ID
	stale, err := svc.repo.FindByID(ctx, id)
	if err != nil || stale == nil {
		t.Fatalf("read key: %v", err)
	}
	now := time.Now().UTC()
	for _, at := range []time.Time{now, now.Add(-time.Minute)} {
		if err := svc.repo.MarkUsed(ctx, id, at); err != nil {
			t.Fatal(err)
		}
	}
	stale.Disabled = true
	if err := svc.repo.Update(ctx, stale); err != nil {
		t.Fatal(err)
	}
	keys, err := svc.repo.List(ctx)
	if err != nil || len(keys) != 1 || keys[0].KeyHash != "" || !keys[0].Disabled || keys[0].LastUsedAt == nil || !keys[0].LastUsedAt.Equal(now) {
		t.Fatalf("metadata not preserved: %v", err)
	}
	if err := svc.Revoke(ctx, id); err != nil {
		t.Fatal(err)
	}
	stale.Disabled = false
	if err := svc.repo.Update(ctx, stale); err == nil {
		t.Fatal("revived revoked key")
	}
}

func TestApiKeyService_AuthenticateRejectsDisabled(t *testing.T) {
	svc := newApiKeyTestService(t)
	ctx := context.Background()

	result, err := svc.Create(ctx, "tester", ApiKeyCreateInput{Name: "disabled", Role: "admin"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := svc.ToggleDisabled(ctx, result.ApiKey.ID, true); err != nil {
		t.Fatalf("ToggleDisabled: %v", err)
	}
	if _, _, err := svc.Authenticate(ctx, result.PlainKey); err == nil {
		t.Fatalf("expected error for disabled key")
	}
}
