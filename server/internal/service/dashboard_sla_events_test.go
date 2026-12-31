package service

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type slaTransitions struct {
	repository.BackupTaskRepository
	snapshot repository.TaskSLASnapshot
}

func (r *slaTransitions) ListSLASnapshots(context.Context) ([]repository.TaskSLASnapshot, error) {
	return []repository.TaskSLASnapshot{r.snapshot}, nil
}
func TestSLAViolationRearmsAfterRecovery(t *testing.T) {
	now := time.Now().UTC()
	tasks := &slaTransitions{snapshot: repository.TaskSLASnapshot{ID: 7, Name: "nightly", SLAHoursRPO: 6, CreatedAt: now.Add(-24 * time.Hour)}}
	svc := NewDashboardService(tasks, nil, nil)
	events := NewEventBroadcaster()
	ch, unsubscribe := events.Subscribe(3)
	defer unsubscribe()
	scan := func() { svc.scanAndDispatchSLA(t.Context(), events, 24*time.Hour) }
	check := func(never bool) {
		t.Helper()
		select {
		case event := <-ch:
			if event.Type != model.NotificationEventSLAViolation || event.Fields["taskId"] != uint(7) || event.Fields["neverSucceeded"] != never {
				t.Fatalf("unexpected alert: %+v", event)
			}
		default:
			t.Fatal("missing SLA alert")
		}
	}
	scan()
	check(true)
	scan()
	tasks.snapshot.LastSuccessAt = &now
	scan()
	if len(ch) != 0 {
		t.Fatal("duplicate or recovery notification")
	}
	past := now.Add(-7 * time.Hour)
	tasks.snapshot.LastSuccessAt = &past
	scan()
	check(false)
}
