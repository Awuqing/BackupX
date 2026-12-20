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

func openTestDB(t *testing.T) context.Context {
	t.Helper()
	return context.Background()
}

func newStorageTestRepository(t *testing.T) *GormStorageTargetRepository {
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
	return NewStorageTargetRepository(db)
}

func TestCreatePreservesDisabledStorageTarget(t *testing.T) {
	ctx := context.Background()
	repo := newStorageTestRepository(t)
	target := &model.StorageTarget{Name: "paused", Type: "local_disk", Enabled: false, ConfigCiphertext: "{}"}
	if err := repo.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	stored, err := repo.FindByID(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored == nil || stored.Enabled || target.Enabled {
		t.Fatal("disabled storage target was activated on creation")
	}
}

func TestStorageTestResultCannotOverwriteSettingsOrRecreateTarget(t *testing.T) {
	ctx := context.Background()
	repo := newStorageTestRepository(t)
	item := &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "old"}
	if err := repo.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	old := *item
	if err := repo.ToggleStar(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	item.ConfigCiphertext = "current"
	item.QuotaBytes = 1024
	if err := repo.Update(ctx, item); err != nil {
		t.Fatal(err)
	}
	save := func(snapshot model.StorageTarget, at time.Time, want bool) {
		t.Helper()
		snapshot.LastTestedAt = &at
		snapshot.LastTestStatus = "success"
		saved, err := repo.SaveTestResult(ctx, &snapshot)
		if err != nil || saved != want {
			t.Fatalf("saved=%v want=%v err=%v", saved, want, err)
		}
	}
	now := time.Now().UTC()
	save(old, now, false)
	save(*item, now, true)
	save(*item, now.Add(-time.Minute), false)
	save(old, now.Add(time.Minute), false)
	stored, err := repo.FindByID(ctx, item.ID)
	if err != nil || stored == nil || !stored.Starred || stored.QuotaBytes != 1024 || stored.ConfigCiphertext != "current" || stored.LastTestedAt == nil || !stored.LastTestedAt.Equal(now) {
		t.Fatalf("target configuration or test result changed, err=%v", err)
	}
	if deleted, err := repo.DeleteIfUnused(ctx, item.ID, nil); err != nil || !deleted {
		t.Fatal(err)
	}
	save(*item, now.Add(time.Minute), false)
	if err := repo.Update(ctx, item); err == nil {
		t.Fatal("stale edit succeeded")
	}
	if stored, err := repo.FindByID(ctx, item.ID); err != nil || stored != nil {
		t.Fatal("a late response recreated the target")
	}
}

func TestStorageTargetRepositoryCRUD(t *testing.T) {
	ctx := openTestDB(t)
	repo := newStorageTestRepository(t)
	item := &model.StorageTarget{
		Name:             "local",
		Type:             "local_disk",
		Enabled:          true,
		ConfigCiphertext: "ciphertext",
		ConfigVersion:    1,
		LastTestStatus:   "unknown",
	}
	if err := repo.Create(ctx, item); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	stored, err := repo.FindByID(ctx, item.ID)
	if err != nil {
		t.Fatalf("FindByID returned error: %v", err)
	}
	if stored == nil || stored.Name != "local" {
		t.Fatalf("unexpected stored target: %#v", stored)
	}
	byName, err := repo.FindByName(ctx, "local")
	if err != nil {
		t.Fatalf("FindByName returned error: %v", err)
	}
	if byName == nil || byName.ID != item.ID {
		t.Fatalf("expected target lookup by name to match, got %#v", byName)
	}
	stored.Description = "updated"
	if err := repo.Update(ctx, stored); err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	items, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if len(items) != 1 || items[0].Description != "updated" {
		t.Fatalf("unexpected list result: %#v", items)
	}
	if deleted, err := repo.DeleteIfUnused(ctx, item.ID, nil); err != nil || !deleted {
		t.Fatalf("Delete returned error: %v", err)
	}
	deleted, err := repo.FindByID(ctx, item.ID)
	if err != nil {
		t.Fatalf("FindByID after delete returned error: %v", err)
	}
	if deleted != nil {
		t.Fatalf("expected target to be deleted, got %#v", deleted)
	}
}

func TestStorageEditChecksRevisionAndPreservesConcurrentTest(t *testing.T) {
	ctx, repo := t.Context(), newStorageTestRepository(t)
	before := model.StorageTarget{Name: "disk", Type: "local_disk", ConfigCiphertext: "v1", Enabled: true}
	if err := repo.Create(ctx, &before); err != nil {
		t.Fatal(err)
	}
	if err := repo.ToggleStar(ctx, before.ID); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	test := before
	test.LastTestedAt, test.LastTestStatus = &at, "success"
	if ok, err := repo.SaveTestResult(ctx, &test); err != nil || !ok {
		t.Fatalf("save test: %v %v", ok, err)
	}
	renamed := before
	renamed.Name = "current"
	if ok, err := repo.UpdateIfCurrent(ctx, &renamed, &before); err != nil || !ok {
		t.Fatalf("save metadata: %v %v", ok, err)
	}
	other := before
	other.ConfigCiphertext = "stale"
	if ok, err := repo.UpdateIfCurrent(ctx, &other, &before); err != nil || ok {
		t.Fatalf("stale edit: %v %v", ok, err)
	}
	stored, err := repo.FindByID(ctx, before.ID)
	if err != nil || stored == nil || !stored.Starred || stored.LastTestStatus != "success" || stored.Name != "current" || stored.ConfigCiphertext != "v1" {
		t.Fatalf("concurrent updates lost: %v", err)
	}
	next := *stored
	next.ConfigCiphertext, next.LastTestedAt, next.LastTestStatus = "v2", nil, "unknown"
	if ok, err := repo.UpdateIfCurrent(ctx, &next, stored); err != nil || !ok {
		t.Fatalf("save configuration: %v %v", ok, err)
	}
	stored, err = repo.FindByID(ctx, before.ID)
	if err != nil || stored == nil || stored.LastTestedAt != nil || stored.LastTestStatus != "unknown" {
		t.Fatalf("test for old configuration retained: %v", err)
	}
}
