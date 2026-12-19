package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/model"
	"gorm.io/gorm"
)

func newNotificationTestRepository(t *testing.T) *GormNotificationRepository {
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
	return NewNotificationRepository(db)
}

func TestNotificationRepositoryCRUD(t *testing.T) {
	ctx := context.Background()
	repo := newNotificationTestRepository(t)
	item := &model.Notification{
		Type:             "webhook",
		Name:             "ops-webhook",
		ConfigCiphertext: "ciphertext",
		Enabled:          true,
		OnSuccess:        false,
		OnFailure:        true,
	}
	if err := repo.Create(ctx, item); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	stored, err := repo.FindByName(ctx, "ops-webhook")
	if err != nil {
		t.Fatalf("FindByName returned error: %v", err)
	}
	if stored == nil || stored.Name != "ops-webhook" {
		t.Fatalf("unexpected notification: %#v", stored)
	}
	enabledForFailure, err := repo.ListEnabledForEvent(ctx, false)
	if err != nil {
		t.Fatalf("ListEnabledForEvent returned error: %v", err)
	}
	if len(enabledForFailure) != 1 {
		t.Fatalf("expected one failure notification, got %d", len(enabledForFailure))
	}
	stored.OnSuccess = true
	if err := repo.Update(ctx, stored); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	enabledForSuccess, err := repo.ListEnabledForEvent(ctx, true)
	if err != nil {
		t.Fatalf("ListEnabledForEvent returned error: %v", err)
	}
	if len(enabledForSuccess) != 1 {
		t.Fatalf("expected one success notification, got %d", len(enabledForSuccess))
	}
	if err := repo.Delete(ctx, item.ID); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}
}

func TestNotificationKeepsExplicitFlagsAndDeletedState(t *testing.T) {
	repo := newNotificationTestRepository(t)
	ctx := t.Context()
	for _, enabled := range []bool{false, true} {
		for _, failure := range []bool{false, true} {
			item := &model.Notification{Name: "alerts", Type: "webhook", ConfigCiphertext: "fixture", Enabled: enabled, OnFailure: failure}
			if err := repo.Create(ctx, item); err != nil {
				t.Fatal(err)
			}
			got, err := repo.FindByID(ctx, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || got.Enabled != enabled || got.OnFailure != failure || item.Enabled != enabled || item.OnFailure != failure {
				t.Fatalf("flags changed after create: desired enabled=%v failure=%v", enabled, failure)
			}
			if err := repo.Delete(ctx, item.ID); err != nil {
				t.Fatal(err)
			}
			if err := repo.Update(ctx, item); !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("stale notification update: %v", err)
			}
		}
	}
}
