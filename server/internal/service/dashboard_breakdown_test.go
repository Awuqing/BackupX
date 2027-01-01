package service

import (
	"context"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type dashboardTaskList struct {
	repository.BackupTaskRepository
	items []model.BackupTask
}

func (r dashboardTaskList) List(context.Context, repository.BackupTaskListOptions) ([]model.BackupTask, error) {
	return r.items, nil
}

func TestDashboardBreakdownWithoutOptionalServices(t *testing.T) {
	tasks := dashboardTaskList{items: []model.BackupTask{
		{Type: "mysql", NodeID: 7, Node: model.Node{Name: "edge"}},
		{Type: "mysql", NodeID: 7},
		{Type: "postgresql", NodeID: 7},
		{Type: "sqlite"},
		{Type: "sqlserver", NodeID: 9},
		{Type: "saphana"},
		{Type: "custom", NodeID: 7},
	}}
	records := repository.NewBackupRecordRepository(newServiceTestDatabase(t))
	svc := NewDashboardService(tasks, records, nil)
	svc.SetClusterDependencies(nil, "1.2.3")
	stats, err := svc.Breakdown(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{"mysql": "MySQL", "postgresql": "PostgreSQL", "sqlite": "SQLite", "sqlserver": "SQL Server", "saphana": "SAP HANA", "custom": "custom"}
	if len(stats.ByType) != len(labels) || stats.ByType[0].Key != "mysql" || stats.ByType[0].Count != 2 {
		t.Fatalf("types: %+v", stats.ByType)
	}
	for _, item := range stats.ByType {
		if want, ok := labels[item.Key]; !ok || item.Label != want {
			t.Errorf("unexpected type: %+v", item)
		}
		delete(labels, item.Key)
	}
	wantNodes := []BreakdownItem{{Key: "7", Label: "edge", Count: 4}, {Key: "0", Label: "本机 Master", Count: 2}, {Key: "9", Label: "节点 #9", Count: 1}}
	if len(stats.ByNode) != len(wantNodes) {
		t.Fatalf("nodes: %+v", stats.ByNode)
	}
	for i, want := range wantNodes {
		if got := stats.ByNode[i]; got != want {
			t.Errorf("node %d: got %+v, want %+v", i, got, want)
		}
	}
	if stats.ByStorage == nil || len(stats.ByStorage) != 0 {
		t.Errorf("storage: %+v", stats.ByStorage)
	}
	cluster, err := svc.ClusterOverview(t.Context())
	if err != nil || cluster.MasterVersion != "1.2.3" || cluster.Nodes == nil || len(cluster.Nodes) != 0 {
		t.Fatalf("cluster: %+v, %v", cluster, err)
	}
	performance, err := svc.NodePerformance(t.Context(), 0)
	if err != nil || performance == nil || len(performance) != 0 {
		t.Fatalf("performance: %+v, %v", performance, err)
	}
}
