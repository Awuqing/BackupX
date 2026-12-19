package service

import (
	"testing"

	"backupx/server/internal/notify"
	"backupx/server/internal/storage/codec"
)

func TestNotificationMasksEndpointAndKeepsOnlyCurrentProvider(t *testing.T) {
	_, svc, _, _, _, repo := newDashboardNotificationTestDeps(t)
	svc.registry.Register(notify.NewWebhookNotifier())
	svc.registry.Register(notify.NewTelegramNotifier())
	ctx := t.Context()
	input := NotificationUpsertInput{Name: "events", Type: "webhook", Config: map[string]any{"url": "https://example.invalid/hooks/demo", "secret": "fixture"}}
	created, err := svc.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if created.Config["url"] != "********" || created.Config["secret"] != "********" {
		t.Fatal("webhook credentials exposed")
	}
	input.Name = "renamed"
	input.Config = created.Config
	if _, err := svc.Update(ctx, created.ID, input); err != nil {
		t.Fatal(err)
	}
	row, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := svc.cipher.DecryptJSON(row.ConfigCiphertext, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["url"] != "https://example.invalid/hooks/demo" || raw["secret"] != "fixture" {
		t.Fatal("mask replaced existing credentials")
	}
	raw["password"] = "old"
	row.ConfigCiphertext, err = svc.cipher.EncryptJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(ctx, row); err != nil {
		t.Fatal(err)
	}
	legacy, err := svc.Get(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := legacy.Config["password"]; ok {
		t.Fatal("stale provider fields in response")
	}
	input.Type = "telegram"
	input.Config = map[string]any{"botToken": "********", "chatId": "1"}
	if _, err := svc.Update(ctx, row.ID, input); err == nil {
		t.Fatal("a mask is not a new credential")
	}
	input.Config = map[string]any{"botToken": "fixture", "chatId": "1", "secret": "old"}
	updated, err := svc.Update(ctx, row.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Config) != 2 || !codec.IsMaskedString(updated.Config["botToken"].(string)) {
		t.Fatal("unexpected telegram detail")
	}
	after, err := repo.FindByID(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw = nil
	if err := svc.cipher.DecryptJSON(after.ConfigCiphertext, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 2 || raw["botToken"] != "fixture" {
		t.Fatal("provider change must drop stale properties")
	}
}
