package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

func TestAgentReadDiscoveryStoresOnlyDatabaseNames(t *testing.T) {
	svc, _, _, queue, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	for _, tc := range []struct {
		success   bool
		raw, want string
	}{
		{true, `{"databases":["app","报表"],"debug":"private-fixture"}`, `{"databases":["app","报表"]}`},
		{true, `{"databases":null}`, `{"databases":[]}`},
		{true, `{"other":"private-fixture"}`, ""},
		{true, `{"databases":"private-fixture"}`, ""},
		{false, `{"databases":["private-fixture"]}`, ""},
	} {
		cmd := &model.AgentCommand{Type: model.AgentCommandTypeDiscoverDB, Status: model.AgentCommandStatusDispatched, NodeID: owner.ID}
		if err := queue.Create(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		report := AgentCommandResult{Success: tc.success, ErrorMessage: "private-fixture", Result: []byte(tc.raw)}
		if err := svc.SubmitCommandResult(ctx, owner, cmd.ID, report); err != nil {
			t.Fatal(err)
		}
		row, err := queue.FindByID(ctx, cmd.ID)
		if err != nil || row == nil || row.Result != tc.want || strings.Contains(row.ErrorMessage, "private-fixture") {
			t.Fatalf("unexpected discovery reply: %v", err)
		}
		if tc.want != "" && (row.Status != model.AgentCommandStatusSucceeded || row.ErrorMessage != "") || tc.want == "" && (row.Status != model.AgentCommandStatusFailed || row.ErrorMessage == "") {
			t.Fatal("incorrect command outcome")
		}
	}
}

func TestAgentReadExpiredBeforePoll(t *testing.T) {
	svc, _, _, queue, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	for _, kind := range []string{model.AgentCommandTypeDiscoverDB, model.AgentCommandTypeListDir, model.AgentCommandTypeRunTask} {
		cmd := &model.AgentCommand{NodeID: owner.ID, Type: kind, Payload: `{"fixture":true}`, CreatedAt: time.Now().UTC().Add(-time.Minute)}
		if err := queue.Create(ctx, cmd); err != nil {
			t.Fatal(err)
		}
		item, err := svc.PollCommand(ctx, owner)
		if err != nil {
			t.Fatal(err)
		}
		if kind == model.AgentCommandTypeRunTask {
			if item == nil || item.ID != cmd.ID {
				t.Fatal("lost queued backup")
			}
			continue
		}
		if item != nil {
			t.Fatal("expired read delivered")
		}
		row, err := queue.FindByID(ctx, cmd.ID)
		if err != nil || row == nil || row.Status != model.AgentCommandStatusTimeout || row.Payload != "" || row.CompletedAt == nil {
			t.Fatalf("expired %s: %v", kind, err)
		}
	}
}

func TestAgentReadWaitStopsPendingAndDispatched(t *testing.T) {
	svc, _, _, queue, owner, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	for _, claimed := range []bool{false, true} {
		for _, canceled := range []bool{false, true} {
			id, err := svc.EnqueueCommand(ctx, owner.ID, model.AgentCommandTypeDiscoverDB, map[string]string{"password": "sample"})
			if err != nil {
				t.Fatal(err)
			}
			if claimed {
				item, err := svc.PollCommand(ctx, owner)
				if err != nil || item == nil || item.ID != id {
					t.Fatalf("poll: %v", err)
				}
			}
			waitCtx, cancel := context.WithCancel(ctx)
			want := model.AgentCommandStatusTimeout
			if canceled {
				cancel()
				want = model.AgentCommandStatusCanceled
			}
			_, err = svc.WaitForCommandResult(waitCtx, id, time.Microsecond)
			cancel()
			var appErr *apperror.AppError
			if canceled && !errors.Is(err, context.Canceled) || !canceled && (!errors.As(err, &appErr) || appErr.Status != 504) {
				t.Fatalf("wait: %v", err)
			}
			if err := svc.SubmitCommandResult(ctx, owner, id, AgentCommandResult{Success: true, Result: []byte(`{"databases":["late"]}`)}); err != nil {
				t.Fatal(err)
			}
			row, err := queue.FindByID(ctx, id)
			if err != nil || row == nil || row.Status != want || row.Payload != "" || row.CompletedAt == nil || row.Result != "" {
				t.Fatalf("want %s, claimed=%t: %v", want, claimed, err)
			}
			if item, err := svc.PollCommand(ctx, owner); err != nil || item != nil {
				t.Fatalf("stopped read delivered: %v", err)
			}
		}
	}
}
