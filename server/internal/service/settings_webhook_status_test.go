package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/storage/codec"
)

func TestSettingsWebhookStatusAndConcurrentReplacements(t *testing.T) {
	ctx := t.Context()
	store := settingsTestStore(t)
	const endpoint = "https://fixture.invalid/token"
	if err := store.Upsert(ctx, &model.SystemConfig{Key: SettingKeyAuditWebhookURL, Value: endpoint}); err != nil {
		t.Fatal(err)
	}
	s := NewSettingsService(store, codec.NewConfigCipher("fixture"))
	hook := &settingsWebhook{}
	if err := s.SetAuditWebhookConfigurer(ctx, hook); err != nil {
		t.Fatal(err)
	}
	get := func() *AuditWebhookStatus {
		t.Helper()
		status, err := s.AuditWebhookStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(status)
		if err != nil || strings.Contains(string(body), "fixture") {
			t.Fatal("sensitive status")
		}
		return status
	}
	old := get()
	if !old.Enabled || old.Signed || old.Encrypted || old.Unavailable || old.UpdatedAt == nil || old.Revision == "" {
		t.Fatalf("legacy status: %+v", old)
	}
	results := make(chan error, 2)
	for _, id := range []string{"a", "b"} {
		go func() {
			results <- s.UpdateAuditWebhook(ctx, AuditWebhookUpdate{Mode: "signed", ExpectedRevision: old.Revision, URL: endpoint + id, Secret: "fixture" + id})
		}()
	}
	success, conflict := 0, 0
	for range 2 {
		var app *apperror.AppError
		err := <-results
		if err == nil {
			success++
		} else if errors.As(err, &app) && app.Status == 409 {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 || hook.url != endpoint+strings.TrimPrefix(hook.secret, "fixture") {
		t.Fatal("expected one consistent write and one conflict")
	}
	now := get()
	if !now.Enabled || !now.Signed || !now.Encrypted || now.Revision == old.Revision || now.Unavailable {
		t.Fatalf("saved status: %+v", now)
	}
	if err := s.UpdateAuditWebhook(ctx, AuditWebhookUpdate{ExpectedRevision: now.Revision, Mode: "unsigned", URL: endpoint}); err != nil {
		t.Fatal(err)
	}
	unsigned := get()
	if unsigned.Signed || !unsigned.Enabled || !unsigned.Encrypted || hook.secret != "" {
		t.Fatal("old signing secret retained")
	}
	if err := s.UpdateAuditWebhook(ctx, AuditWebhookUpdate{ExpectedRevision: unsigned.Revision, Mode: "disabled"}); err != nil {
		t.Fatal(err)
	}
	if get().Enabled || hook.url != "" {
		t.Fatal("not disabled")
	}
}

func TestSettingsWebhookRejectAmbiguousReplacementAndRecoverUnreadable(t *testing.T) {
	ctx := t.Context()
	store := settingsTestStore(t)
	if err := store.Upsert(ctx, &model.SystemConfig{Key: SettingKeyAuditWebhookSecret, Value: "broken", Encrypted: true}); err != nil {
		t.Fatal(err)
	}
	s := NewSettingsService(store, codec.NewConfigCipher("fixture"))
	status, err := s.AuditWebhookStatus(ctx)
	if err != nil || !status.Unavailable || status.Enabled {
		t.Fatalf("status: %+v %v", status, err)
	}
	for _, input := range []AuditWebhookUpdate{
		{}, {Mode: "disabled"}, {Mode: "disabled", ExpectedRevision: status.Revision, URL: "https://sink.invalid"},
		{Mode: "signed", ExpectedRevision: status.Revision, URL: "https://sink.invalid", Secret: " "},
		{Mode: "unsigned", ExpectedRevision: status.Revision, URL: " "},
		{Mode: "unsigned", ExpectedRevision: status.Revision, URL: "https://sink.invalid", Secret: "old"},
		{Mode: "unknown", ExpectedRevision: status.Revision},
	} {
		if err := s.UpdateAuditWebhook(ctx, input); err == nil {
			t.Fatal("accepted ambiguous request")
		}
	}
	if err := s.UpdateAuditWebhook(ctx, AuditWebhookUpdate{ExpectedRevision: status.Revision, Mode: "disabled"}); err != nil {
		t.Fatal(err)
	}
	status, err = s.AuditWebhookStatus(ctx)
	if err != nil || status.Unavailable || status.Enabled {
		t.Fatalf("failed to clear: %+v %v", status, err)
	}
}
