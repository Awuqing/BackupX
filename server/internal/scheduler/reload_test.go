package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
	"go.uber.org/zap"
)

type scheduleSnapshot struct {
	fakeTaskRepository
	verify []model.BackupTask
	err    error
}

func (r *scheduleSnapshot) ListVerifySchedulable(context.Context) ([]model.BackupTask, error) {
	return r.verify, r.err
}

type targetNode struct {
	repository.NodeRepository
	node model.Node
}

func (r *targetNode) FindByID(context.Context, uint) (*model.Node, error) { return &r.node, nil }

type scheduleAudit []service.AuditEntry

func (a *scheduleAudit) Record(e service.AuditEntry) { *a = append(*a, e) }

func TestReloadBackupAndVerificationSnapshots(t *testing.T) {
	ctx := t.Context()
	task := model.BackupTask{ID: 7, Name: "daily", NodeID: 8, Enabled: true, CronExpr: "@every 1h", VerifyEnabled: true, VerifyCronExpr: "@every 2h"}
	repo := &scheduleSnapshot{fakeTaskRepository: fakeTaskRepository{items: []model.BackupTask{task}}, verify: []model.BackupTask{task}}
	runner := &fakeRunner{triggered: make(chan uint, 1)}
	svc := NewService(repo, runner, zap.NewNop())
	svc.SetVerifyRunner(previewVerifyRunner{})
	nodes := &targetNode{node: model.Node{ID: 8, Name: "edge", Status: model.NodeStatusOnline, LastSeen: time.Now().Add(-24 * time.Hour)}}
	svc.SetNodeRepository(nodes)
	var audit scheduleAudit
	svc.SetAuditRecorder(&audit)
	if err := svc.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := svc.Stop(ctx); err != nil {
			t.Error(err)
		}
	}()
	if len(svc.cron.Entries()) != 2 {
		t.Fatal("missing backup or verify schedule")
	}
	run := svc.cron.Entry(svc.entries[7]).Job
	run.Run()
	if len(runner.triggered) > 0 || len(audit) != 1 || audit[0].Action != "scheduled_skip" {
		t.Fatalf("stale heartbeat: %+v", audit)
	}
	nodes.node.LastSeen = time.Now()
	run.Run()
	if len(runner.triggered) != 1 || <-runner.triggered != 7 {
		t.Fatal("online node did not resume")
	}
	svc.cron.Entry(svc.verifyEntries[7]).Job.Run()
	if len(audit) != 3 || audit[1].Action != "scheduled_run" || audit[2].Category != "backup_verify" {
		t.Fatalf("audit sequence: %+v", audit)
	}
	repo.items = nil
	repo.err = errors.New("verification list unavailable")
	if !errors.Is(svc.Reload(ctx), repo.err) || len(svc.cron.Entries()) != 2 {
		t.Fatal("partial snapshot discarded active schedules")
	}
	repo.err = nil
	if err := svc.Reload(ctx); err != nil || len(svc.cron.Entries()) != 1 || len(svc.entries) != 0 || len(svc.verifyEntries) != 1 {
		t.Fatalf("verification schedule not preserved: %v", err)
	}
	if err := svc.RemoveTask(ctx, 7); err != nil || len(svc.cron.Entries()) != 0 {
		t.Fatalf("stale schedules: %v", err)
	}
}
