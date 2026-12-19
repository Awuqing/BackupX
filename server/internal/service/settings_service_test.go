package service

import (
	"context"
	"path/filepath"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage/codec"
)

type settingsWebhook struct {
	url, secret string
}

func (hook *settingsWebhook) SetWebhook(url, secret string) { hook.url, hook.secret = url, secret }

func settingsTestStore(t *testing.T) *repository.GormSystemConfigRepository {
	t.Helper()
	log, err := logger.New(config.LogConfig{Level: "error"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "settings.db")}, log)
	if err != nil {
		t.Fatal(err)
	}
	closeTestDatabase(t, db)
	return repository.NewSystemConfigRepository(db)
}

func TestSettingsExposeOnlyPublicFields(t *testing.T) {
	ctx := context.Background()
	store := settingsTestStore(t)
	for _, item := range []model.SystemConfig{
		{Key: jwtSecretKey, Value: "example"},
		{Key: encryptionKeyKey, Value: "example"},
		{Key: SettingKeySiteName, Value: "site"},
		{Key: SettingKeyLanguage, Value: "encrypted", Encrypted: true},
		{Key: "future.internal.setting", Value: "hidden"},
		{Key: SettingKeyAuditWebhookURL, Value: "https://example.invalid/audit"},
		{Key: SettingKeyAuditWebhookSecret, Value: "before"},
	} {
		if err := store.Upsert(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewSettingsService(store, codec.NewConfigCipher("fixture"))
	hook := &settingsWebhook{}
	if err := svc.SetAuditWebhookConfigurer(ctx, hook); err != nil || hook.secret != "before" {
		t.Fatalf("internal webhook not initialized: %v", err)
	}
	values, err := svc.GetAll(ctx)
	if err != nil || len(values) != 1 || values[SettingKeySiteName] != "site" {
		t.Fatalf("read returned unexpected fields: %d, %v", len(values), err)
	}
	values, err = svc.Update(ctx, map[string]string{SettingKeyAuditWebhookSecret: "after", SettingKeyAuditRetentionDays: "30", jwtSecretKey: "ignored"})
	if err != nil || len(values) != 2 || values[SettingKeySiteName] != "site" || values[SettingKeyAuditRetentionDays] != "30" {
		t.Fatalf("write returned unexpected fields: %d, %v", len(values), err)
	}
	if hook.secret != "after" || hook.url != "https://example.invalid/audit" {
		t.Fatal("internal settings lost on partial update")
	}
	if cfg, err := store.GetByKey(ctx, jwtSecretKey); err != nil || cfg == nil || cfg.Value != "example" {
		t.Fatal("internal configuration changed")
	}
}

func TestSettingsRejectInvalidRetentionBeforeOtherWrites(t *testing.T) {
	ctx := context.Background()
	svc := NewSettingsService(settingsTestStore(t), codec.NewConfigCipher("fixture"))
	for _, raw := range []string{"-1", "3651", "1.5", "abc", ""} {
		if _, err := svc.Update(ctx, map[string]string{SettingKeyAuditRetentionDays: raw, SettingKeySiteName: "partial"}); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	if got, err := svc.GetAll(ctx); err != nil || len(got) != 0 {
		t.Fatalf("saved partial settings: %v %v", got, err)
	}
	for _, raw := range []string{"0", "3650"} {
		if _, err := svc.Update(ctx, map[string]string{SettingKeyAuditRetentionDays: raw}); err != nil {
			t.Fatal(err)
		}
	}
}
