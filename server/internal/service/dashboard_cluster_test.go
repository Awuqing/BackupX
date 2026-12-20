package service

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func TestNodePerformanceKeepsOldLocalAndRemovedNodeRecords(t *testing.T) {
	svc, _, _, tasks, records, _ := newDashboardNotificationTestDeps(t)
	svc.SetClusterDependencies(&nodeRepoStub{nodes: []model.Node{
		{ID: 3, Name: "master", IsLocal: true}, {ID: 8, Name: "idle"},
	}}, "")
	ctx := context.Background()
	if err := tasks.Create(ctx, &model.BackupTask{Name: "files", StorageTargetID: 1, Type: "file"}); err != nil {
		t.Fatal(err)
	}
	for _, record := range []model.BackupRecord{
		{Status: "success", FileSize: 200, DurationSeconds: 40},
		{NodeID: 3, Status: "success", FileSize: 100, DurationSeconds: 10},
		{NodeID: 3, Status: "running"},
		{NodeID: 7, Status: "failed"},
	} {
		record.StorageTargetID = 1
		record.TaskID = 1
		record.StartedAt = time.Now().UTC()
		if err := records.Create(ctx, &record); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := svc.NodePerformance(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || !rows[0].IsLocal || rows[0].NodeID != 3 || rows[0].TotalRuns != 3 || rows[0].SuccessRuns != 2 || rows[0].AvgDurationSecs != 25 || rows[0].TotalBytes != 300 || rows[0].SuccessRate != 2.0/3.0 {
		t.Fatalf("unexpected local performance: %+v", rows)
	}
	if rows[1].NodeID != 7 || rows[1].FailedRuns != 1 || rows[2].NodeID != 8 || rows[2].TotalRuns != 0 {
		t.Fatalf("missing remote activity: %+v", rows)
	}
}

func TestClusterOverviewUsesHeartbeatAndExcludesDynamicPoolsFromLocalTasks(t *testing.T) {
	db := newServiceTestDatabase(t)
	tasks := repository.NewBackupTaskRepository(db)
	ctx := t.Context()
	targets := repository.NewStorageTargetRepository(db)
	if err := targets.Create(ctx, &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "fixture"}); err != nil {
		t.Fatal(err)
	}
	svc := NewDashboardService(tasks, repository.NewBackupRecordRepository(db), targets)
	old := time.Now().UTC().Add(-time.Hour)
	nodes := repository.NewNodeRepository(db)
	if err := nodes.BatchCreate(ctx, []*model.Node{
		{ID: 4, Name: "master", Token: "local", IsLocal: true, Status: model.NodeStatusOnline, LastSeen: old},
		{ID: 5, Name: "remote", Token: "remote", Status: model.NodeStatusOnline, LastSeen: old},
	}); err != nil {
		t.Fatal(err)
	}
	svc.SetClusterDependencies(nodes, "v2.6.0")
	for _, task := range []model.BackupTask{
		{Name: "local"},
		{Name: "fixed", NodeID: 4},
		{Name: "pool", NodePoolTag: "db"},
		{Name: "remote", NodeID: 5},
	} {
		task.StorageTargetID = 1
		task.Type = "file"
		if err := tasks.Create(ctx, &task); err != nil {
			t.Fatal(err)
		}
	}
	cluster, err := svc.ClusterOverview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cluster.OnlineNodes != 1 || cluster.OfflineNodes != 1 || cluster.Nodes[1].Status != model.NodeStatusOffline {
		t.Fatalf("unexpected status: %+v", cluster)
	}
	if cluster.Nodes[0].TaskCount != 2 || cluster.Nodes[1].TaskCount != 1 {
		t.Fatalf("unexpected task counts: %+v", cluster.Nodes)
	}
}
