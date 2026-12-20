package service

import (
	"slices"
	"testing"

	"backupx/server/internal/model"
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

func TestNotificationSubscriptionUpdateAndDelivery(t *testing.T) {
	_, svc, fake, _, _, _ := newDashboardNotificationTestDeps(t)
	ctx := t.Context()
	input := NotificationUpsertInput{
		Name: "events", Type: "webhook", Enabled: true, OnFailure: true,
		EventTypes: []string{" verify_failed ", "storage_capacity_warning", "verify_failed"},
		Config:     map[string]any{"url": "https://example.invalid"},
	}
	created, err := svc.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if created.OnFailure || !slices.Equal(created.EventTypes, []string{"verify_failed", "storage_capacity_warning"}) {
		t.Fatal("event whitelist must take precedence over legacy flags")
	}
	input.EventTypes = nil
	input.Name = "renamed"
	renamed, err := svc.Update(ctx, created.ID, input)
	if err != nil || !slices.Equal(renamed.EventTypes, created.EventTypes) {
		t.Fatalf("old client lost subscriptions: %v", err)
	}
	send := func(event string) {
		t.Helper()
		if err := svc.DispatchEvent(ctx, event, "test", "", nil); err != nil {
			t.Fatal(err)
		}
	}
	send(model.NotificationEventBackupFailed)
	send(model.NotificationEventVerifyFailed)
	if len(fake.messages) != 1 || fake.messages[0].Fields["eventType"] != "verify_failed" {
		t.Fatal("unexpected explicit delivery")
	}
	input.EventTypes = []string{"backup_failed,verify_failed"}
	if _, err := svc.Update(ctx, created.ID, input); err == nil {
		t.Fatal("invalid event accepted")
	}
	input.EventTypes = []string{}
	if _, err := svc.Update(ctx, created.ID, input); err != nil {
		t.Fatal(err)
	}
	send(model.NotificationEventVerifyFailed)
	send(model.NotificationEventBackupFailed)
	if len(fake.messages) != 2 || fake.messages[1].Fields["eventType"] != "backup_failed" {
		t.Fatal("failed to restore legacy delivery")
	}
	input.Enabled = false
	if _, err := svc.Update(ctx, created.ID, input); err != nil {
		t.Fatal(err)
	}
	send(model.NotificationEventBackupFailed)
	if len(fake.messages) != 2 {
		t.Fatal("disabled channel received an event")
	}
}

func TestNotificationEndpointRequiresNewCredentials(t *testing.T) {
	_, svc, _, _, _, _ := newDashboardNotificationTestDeps(t)
	svc.registry.Register(notify.NewWebhookNotifier())
	ctx := t.Context()
	input := NotificationUpsertInput{Name: "site", Type: "webhook", Config: map[string]any{"url": "https://example.invalid/site", "secret": "fixture"}}
	created, err := svc.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	input.Config = map[string]any{"url": "https://example.invalid/new", "secret": "********"}
	if _, err := svc.Update(ctx, created.ID, input); err == nil {
		t.Fatal("credential unexpectedly followed changed endpoint")
	}
	input.Config["secret"] = "replacement"
	if _, err := svc.Update(ctx, created.ID, input); err != nil {
		t.Fatal(err)
	}
	input.Config = map[string]any{"url": "https://example.invalid/other", "secret": nil}
	cleared, err := svc.Update(ctx, created.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cleared.Config["secret"]; ok {
		t.Fatal("optional credential was not cleared")
	}
	email := map[string]any{"host": "smtp.example.invalid", "port": 587.0, "password": "fixture"}
	if err := checkNotificationEndpoint("email", email, map[string]any{"host": "smtp.example.invalid", "port": 587}, nil); err != nil {
		t.Fatal(err)
	}
	if err := checkNotificationEndpoint("email", email, map[string]any{"host": "smtp.example.invalid", "port": 465}, nil); err == nil {
		t.Fatal("unexpected port change with stored password")
	}
}
