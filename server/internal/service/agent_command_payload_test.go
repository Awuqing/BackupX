package service

import (
	"encoding/json"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/storage/codec"
)

func TestPrivateAgentCommandsEncryptedUntilOwnerClaims(t *testing.T) {
	svc, _, _, queue, owner, other := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	for _, kind := range []string{model.AgentCommandTypeDiscoverDB, model.AgentCommandTypeDeleteStorageObject} {
		msg := map[string]any{"password": "test-marker", "storagePath": "example/data"}
		id, err := svc.EnqueueCommand(ctx, owner.ID, kind, msg)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := queue.FindByID(ctx, id)
		if err != nil || stored == nil || !strings.HasPrefix(stored.Payload, privateCommandPrefix) || strings.Contains(stored.Payload, "test-marker") {
			t.Fatal("unprotected queue entry")
		}
		if item, err := svc.PollCommand(ctx, other); err != nil || item != nil {
			t.Fatal("cross-node command")
		}
		item, err := svc.PollCommand(ctx, owner)
		if err != nil || item == nil || item.ID != id || item.Type != kind {
			t.Fatalf("poll: %v", err)
		}
		var payload map[string]string
		if err := json.Unmarshal(item.Payload, &payload); err != nil || payload["password"] != "test-marker" || payload["storagePath"] != "example/data" {
			t.Fatal("wire payload changed")
		}
		row, err := queue.FindByID(ctx, id)
		if err != nil || row == nil || row.Payload != "" {
			t.Fatal("claimed command still has parameters")
		}
		if item, err := svc.PollCommand(ctx, owner); err != nil || item != nil {
			t.Fatal("command delivered twice")
		}
	}
}

func TestPrivateAgentCommandReadCompatibilityAndFailure(t *testing.T) {
	svc, _, _, queue, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	legacy := &model.AgentCommand{NodeID: owner.ID, Type: model.AgentCommandTypeDiscoverDB, Payload: `{"host":"fixture.invalid"}`}
	if err := queue.Create(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	item, err := svc.PollCommand(ctx, owner)
	if err != nil || item == nil || string(item.Payload) != legacy.Payload {
		t.Fatalf("legacy: %v", err)
	}
	id, err := svc.EnqueueCommand(ctx, owner.ID, legacy.Type, map[string]string{"password": "test-marker"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := queue.FindByID(ctx, id)
	if err != nil || row == nil {
		t.Fatal("pending command not found")
	}
	row.NodeID++
	if _, err := svc.readCommand(row); err == nil {
		t.Error("node binding lost")
	}
	row.NodeID--
	row.Type = model.AgentCommandTypeDeleteStorageObject
	if _, err := svc.readCommand(row); err == nil {
		t.Error("command binding lost")
	}
	svc.cipher = codec.NewConfigCipher("another-fixture")
	if item, err := svc.PollCommand(ctx, owner); err == nil || item != nil {
		t.Fatal("unreadable payload delivered")
	}
	failed, err := queue.FindByID(ctx, id)
	if err != nil || failed == nil || failed.Status != model.AgentCommandStatusFailed || failed.Payload != "" || failed.CompletedAt == nil ||
		strings.Contains(failed.ErrorMessage, "test-marker") {
		t.Fatal("invalid terminal state")
	}
	svc.cipher = nil
	if _, err := svc.EnqueueCommand(ctx, owner.ID, legacy.Type, map[string]string{"password": "test-marker"}); err == nil {
		t.Fatal("plaintext fallback")
	}
}
