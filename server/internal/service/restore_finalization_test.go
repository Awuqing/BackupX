package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type interruptedRestoreWrite struct {
	repository.RestoreRecordRepository
	writes  int
	ackLost bool
	path    string
}

func (s *interruptedRestoreWrite) UpdateRunning(ctx context.Context, item *model.RestoreRecord, log string) (bool, error) {
	s.writes++
	if s.writes == 1 {
		if err := os.WriteFile(s.path, []byte("written after restore"), 0600); err != nil {
			return false, err
		}
	}
	if s.ackLost {
		if ok, err := s.RestoreRecordRepository.UpdateRunning(ctx, item, log); !ok || err != nil {
			return ok, err
		}
	}
	return false, errors.New("database-error-marker")
}

func TestRestoreFinalizationDoesNotRepeatRestoreOrAnnounceUnconfirmedSuccess(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ackLost bool
		writes  int
		event   string
	}{
		{"lost acknowledgement", true, 1, model.NotificationEventRestoreSuccess},
		{"write failed", false, 2, model.NotificationEventRestoreFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newRestoreTestHarness(t, false)
			ctx := t.Context()
			source, err := h.execution.RunTaskByIDSync(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			broken := &interruptedRestoreWrite{RestoreRecordRepository: h.restores, ackLost: tc.ackLost, path: filepath.Join(dest, "source", "index.html")}
			h.service.restores = broken
			h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
			events := NewEventBroadcaster()
			h.service.SetEventDispatcher(events)
			stream, stop := events.Subscribe(2)
			defer stop()
			detail, err := h.service.StartSelective(ctx, source.ID, []string{"source/index.html"}, dest, "tester")
			if err != nil || detail == nil || len(stream) != 1 || broken.writes != tc.writes {
				t.Fatalf("detail=%+v err=%v events=%d writes=%d", detail, err, len(stream), broken.writes)
			}
			event := <-stream
			if event.Type != tc.event || strings.Contains(event.Body, "database-error-marker") || (!tc.ackLost && !strings.Contains(event.Body, "目标内容可能已经改变")) {
				t.Fatalf("unexpected notification: %+v", event)
			}
			data, err := os.ReadFile(broken.path)
			if err != nil || string(data) != "written after restore" {
				t.Fatalf("restored twice or missing content: %q %v", data, err)
			}
		})
	}
}
