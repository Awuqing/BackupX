package service

import (
	"context"
	"testing"
	"time"

	"backupx/server/internal/model"
)

func TestClusterOverviewUsesHeartbeatAndExcludesDynamicPoolsFromLocalTasks(t *testing.T) {
	svc, _, _, tasks, _, _ := newDashboardNotificationTestDeps(t)
	ctx := context.Background()
	old := time.Now().UTC().Add(-time.Hour)
	nodes := &nodeRepoStub{nodes: []model.Node{
		{ID: 4, Name: "master", IsLocal: true, Status: model.NodeStatusOnline, LastSeen: old},
		{ID: 5, Name: "remote", Status: model.NodeStatusOnline, LastSeen: old},
	}}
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
