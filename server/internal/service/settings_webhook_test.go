package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/storage/codec"
)

type failingSettings struct{ settingsStore }

func (f failingSettings) UpsertMany(context.Context, []model.SystemConfig) error {
	return errors.New("fixture write failed")
}

func TestSettingsWebhookEncryptLegacyOnSaveAndRestore(t *testing.T) {
	ctx := t.Context()
	store := settingsTestStore(t)
	const endpoint = "https://sink.invalid/audit?token=fixture"
	if err := store.UpsertMany(ctx, []model.SystemConfig{{Key: SettingKeyAuditWebhookURL, Value: endpoint}, {Key: SettingKeyAuditWebhookSecret, Value: "old"}}); err != nil {
		t.Fatal(err)
	}
	cipher := codec.NewConfigCipher("fixture")
	s := NewSettingsService(store, cipher)
	hook := &settingsWebhook{}
	if err := s.SetAuditWebhookConfigurer(ctx, hook); err != nil || hook.url != endpoint || hook.secret != "old" {
		t.Fatalf("read legacy: %v", err)
	}
	if _, err := s.Update(ctx, map[string]string{SettingKeySiteName: "site"}); err != nil {
		t.Fatal(err)
	}
	if item, err := store.GetByKey(ctx, SettingKeyAuditWebhookURL); err != nil || item == nil || item.Encrypted {
		t.Fatal("unrelated update changed legacy credentials")
	}
	if _, err := s.Update(ctx, map[string]string{SettingKeyAuditWebhookSecret: "fixture-next"}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{SettingKeyAuditWebhookURL, SettingKeyAuditWebhookSecret} {
		item, err := store.GetByKey(ctx, key)
		if err != nil || item == nil || !item.Encrypted || item.Value == "" || strings.Contains(item.Value, "fixture") {
			t.Fatal("missing or unprotected credential")
		}
	}
	restarted := NewSettingsService(store, cipher)
	hook = &settingsWebhook{}
	if err := restarted.SetAuditWebhookConfigurer(ctx, hook); err != nil || hook.url != endpoint || hook.secret != "fixture-next" {
		t.Fatalf("reload: %v", err)
	}
	restarted.configs = failingSettings{store}
	if _, err := restarted.Update(ctx, map[string]string{SettingKeyAuditWebhookURL: ""}); err == nil || hook.url != endpoint || hook.secret != "fixture-next" {
		t.Fatal("failed update changed runtime settings")
	}
	wrong := NewSettingsService(store, codec.NewConfigCipher("other"))
	hook = &settingsWebhook{}
	if err := wrong.SetAuditWebhookConfigurer(ctx, hook); err == nil || hook.url != "" || hook.secret != "" {
		t.Fatal("unreadable credentials should not be applied")
	}
	if _, err := wrong.Update(ctx, map[string]string{SettingKeyAuditWebhookURL: ""}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAuditWebhookConfigurer(ctx, hook); err != nil || hook.url != "" || hook.secret != "" {
		t.Fatal("disable did not clear both fields")
	}
}

func TestSettingsWebhookReplacementRequiresExplicitCredentials(t *testing.T) {
	ctx := t.Context()
	s := NewSettingsService(settingsTestStore(t), codec.NewConfigCipher("fixture"))
	hook := &settingsWebhook{}
	if err := s.SetAuditWebhookConfigurer(ctx, hook); err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://sink.invalid/fixture"
	if _, err := s.Update(ctx, map[string]string{SettingKeyAuditWebhookURL: endpoint, SettingKeyAuditWebhookSecret: "fixture"}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []map[string]string{
		{SettingKeyAuditWebhookURL: "https://other.invalid/fixture"},
		{SettingKeyAuditWebhookSecret: "********"},
		{SettingKeyAuditWebhookURL: "", SettingKeyAuditWebhookSecret: "fixture"},
	} {
		if _, err := s.Update(ctx, input); err == nil {
			t.Fatal("ambiguous replacement accepted")
		}
	}
	for _, invalid := range []string{"https://", "ftp://fixture.invalid", "http://fixture:pw@test.invalid", "https://sink.invalid/#fixture", "http://host:90000", "/fixture", "http://bad.invalid/%xx"} {
		if _, err := s.Update(ctx, map[string]string{SettingKeyAuditWebhookURL: invalid, SettingKeyAuditWebhookSecret: "fixture"}); err == nil || strings.Contains(err.Error(), "fixture") {
			t.Fatal("invalid endpoint accepted or leaked")
		}
	}
	if hook.url != endpoint || hook.secret != "fixture" {
		t.Fatal("invalid settings applied")
	}
	if _, err := s.Update(ctx, map[string]string{SettingKeyAuditWebhookURL: "http://127.0.0.1:8080/", SettingKeyAuditWebhookSecret: ""}); err != nil || hook.secret != "" {
		t.Fatalf("explicit clear: %v", err)
	}
}
