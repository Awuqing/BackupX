package metrics

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/repository"
)

type slaSnapshotRepo struct {
	repository.BackupTaskRepository
	items []repository.TaskSLASnapshot
}

func (r slaSnapshotRepo) ListSLASnapshots(context.Context) ([]repository.TaskSLASnapshot, error) {
	return r.items, nil
}

func TestCountSLABreachUsesSuccessfulRunsOrInitialDeadline(t *testing.T) {
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	late := now.Add(-25 * time.Hour)
	boundary := now.Add(-24 * time.Hour)
	for _, tc := range []struct {
		name    string
		created time.Time
		success *time.Time
		want    int
	}{
		{"new task", now, nil, 0},
		{"initial deadline", boundary, nil, 0},
		{"never succeeded", late, nil, 1},
		{"on the boundary", late, &boundary, 0},
		{"last success overdue", late, &late, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := repoSource{
				now: func() time.Time { return now },
				tasks: slaSnapshotRepo{items: []repository.TaskSLASnapshot{{
					SLAHoursRPO: 24, CreatedAt: tc.created, LastSuccessAt: tc.success,
				}}},
			}
			if got, err := source.CountSLABreach(context.Background()); err != nil || got != tc.want {
				t.Fatalf("got %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}
