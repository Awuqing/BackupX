package repository

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/model"
)

func newOAuthSessionTestRepository(t *testing.T) *GormOAuthSessionRepository {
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
	return NewOAuthSessionRepository(db)
}

func TestOAuthSessionRepositoryCRUDAndDeleteExpired(t *testing.T) {
	ctx := context.Background()
	repo := newOAuthSessionTestRepository(t)
	expiresAt := time.Now().UTC().Add(5 * time.Minute)
	session := &model.OAuthSession{
		ProviderType:      "google_drive",
		State:             "oauth-state",
		PayloadCiphertext: "ciphertext",
		ExpiresAt:         expiresAt,
	}
	if err := repo.Create(ctx, session); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	stored, err := repo.FindByState(ctx, "oauth-state")
	if err != nil {
		t.Fatalf("FindByState returned error: %v", err)
	}
	if stored == nil || stored.State != "oauth-state" {
		t.Fatalf("unexpected stored session: %#v", stored)
	}
	now := time.Now().UTC()
	if ok, err := repo.Claim(ctx, stored, now); err != nil || !ok {
		t.Fatalf("Claim returned %v %v", ok, err)
	}
	if err := repo.DeleteExpired(ctx, time.Now().UTC().Add(-time.Minute)); err != nil {
		t.Fatalf("DeleteExpired returned error: %v", err)
	}
	stillThere, err := repo.FindByState(ctx, "oauth-state")
	if err != nil {
		t.Fatalf("FindByState after DeleteExpired returned error: %v", err)
	}
	if stillThere == nil {
		t.Fatalf("expected unexpired session to remain")
	}
	if err := repo.DeleteExpired(ctx, time.Now().UTC().Add(10*time.Minute)); err != nil {
		t.Fatalf("DeleteExpired returned error: %v", err)
	}
	deleted, err := repo.FindByState(ctx, "oauth-state")
	if err != nil {
		t.Fatalf("FindByState after expiration delete returned error: %v", err)
	}
	if deleted != nil {
		t.Fatalf("expected session to be deleted, got %#v", deleted)
	}
}

func TestConcurrentOAuthClaimsConsumeOneUnexpiredPayload(t *testing.T) {
	repo, ctx := newOAuthSessionTestRepository(t), t.Context()
	now := time.Now().UTC()
	session := &model.OAuthSession{ProviderType: "google_drive", State: "single-use", PayloadCiphertext: "encrypted", ExpiresAt: now.Add(time.Minute)}
	if err := repo.Create(ctx, session); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		changed bool
		at      time.Time
	}{
		{false, session.ExpiresAt}, {false, session.ExpiresAt.Add(time.Hour)}, {true, now},
	} {
		stale := *session
		if test.changed {
			stale.PayloadCiphertext = "different"
		}
		if ok, err := repo.Claim(ctx, &stale, test.at); err != nil || ok {
			t.Fatalf("invalid claim: %v %v", ok, err)
		}
	}
	type response struct {
		ok  bool
		err error
	}
	replies := make(chan response, 8)
	for i := 0; i < cap(replies); i++ {
		go func() {
			ok, err := repo.Claim(ctx, session, now)
			replies <- response{ok, err}
		}()
	}
	claimed := 0
	for i := 0; i < cap(replies); i++ {
		res := <-replies
		if res.err != nil {
			t.Error(res.err)
		}
		if res.ok {
			claimed++
		}
	}
	if claimed != 1 {
		t.Fatalf("expected one claim, got %d", claimed)
	}
	item, err := repo.FindByState(ctx, session.State)
	if err != nil || item == nil || item.UsedAt == nil || item.PayloadCiphertext != "" {
		t.Fatal("used payload was retained")
	}
}

func TestOAuthExpiryIgnoresLocalOffsets(t *testing.T) {
	repo, ctx := newOAuthSessionTestRepository(t), t.Context()
	at := time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)
	session := &model.OAuthSession{State: "offset", ProviderType: "google_drive", PayloadCiphertext: "encrypted", ExpiresAt: at.In(time.FixedZone("east", 8*60*60))}
	if err := repo.Create(ctx, session); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.Claim(ctx, session, at); err != nil || ok {
		t.Fatalf("accepted expired authorization: %v %v", ok, err)
	}
	if err := repo.DeleteExpired(ctx, at.In(time.FixedZone("west", -4*60*60))); err != nil {
		t.Fatal(err)
	}
	if stored, err := repo.FindByState(ctx, session.State); err != nil || stored != nil {
		t.Fatal("expired authorization retained")
	}
}
