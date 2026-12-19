package service

import (
	"encoding/json"
	"testing"

	"backupx/server/internal/model"
)

func newTaskTransfer(t *testing.T, names ...string) *TaskExportService {
	t.Helper()
	svc, targets, tasks := newBackupTaskServiceForTest(t)
	nodes := &nodeRepoStub{nodes: []model.Node{{ID: 5, Name: "edge"}}}
	svc.SetNodeRepository(nodes)
	for _, name := range names {
		if err := targets.Create(t.Context(), &model.StorageTarget{Name: name, Type: "local_disk", Enabled: true, ConfigCiphertext: "not-for-export", ConfigVersion: 1}); err != nil {
			t.Fatal(err)
		}
	}
	return NewTaskExportService(svc, tasks, targets, nodes)
}

func TestTransferKeepsBackupModeRetentionAndNodePool(t *testing.T) {
	ctx := t.Context()
	source := newTaskTransfer(t, "primary", "second", "replica")
	for _, input := range []BackupTaskUpsertInput{
		{Name: "website", Type: "file", SourcePaths: []string{"/site", "/static"}, StorageTargetIDs: []uint{2, 1}, ReplicationTargetIDs: []uint{3}, BackupMode: "differential", DiffFullIntervalDays: 3, KeepDaily: 4, KeepWeekly: 3, KeepMonthly: 2, KeepYearly: 1},
		{Name: "pool", Type: "file", SourcePath: "/data", StorageTargetID: 1, NodePoolTag: "edge-pool", Enabled: true, MaxBackups: 4},
		{Name: "dedup", Type: "file", SourcePath: "/repo", StorageTargetID: 1, BackupMode: "repository", RetentionDays: 90},
	} {
		if _, err := source.tasks.Create(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	payload, err := source.Export(ctx, nil)
	if err != nil || payload.Version != "v2" {
		t.Fatalf("export: %v", err)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var loaded ExportPayload
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatal(err)
	}
	target := newTaskTransfer(t, "replica", "second", "primary")
	results, err := target.Import(ctx, loaded)
	if err != nil || len(results) != 3 {
		t.Fatalf("import: %+v %v", results, err)
	}
	for _, result := range results {
		if !result.Success {
			t.Fatalf("failed import: %+v", result)
		}
		detail, err := target.tasks.Get(ctx, result.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		switch result.Name {
		case "website":
			if detail.BackupMode != "differential" || detail.DiffFullIntervalDays != 3 || detail.KeepDaily != 4 || detail.KeepWeekly != 3 || detail.KeepMonthly != 2 || detail.KeepYearly != 1 || detail.RetentionDays != 0 || detail.MaxBackups != 0 || detail.StorageTargetID != 2 || len(detail.StorageTargetIDs) != 2 || detail.StorageTargetIDs[1] != 3 || len(detail.ReplicationTargetIDs) != 1 || detail.ReplicationTargetIDs[0] != 1 || len(detail.SourcePaths) != 2 || detail.Enabled {
				t.Fatalf("lost differential policy: %+v", detail.BackupTaskSummary)
			}
		case "pool":
			if detail.NodePoolTag != "edge-pool" || detail.NodeID != 0 || detail.MaxBackups != 4 || !detail.Enabled {
				t.Fatalf("lost pool binding: %+v", detail.BackupTaskSummary)
			}
		case "dedup":
			if detail.BackupMode != "repository" || detail.RetentionDays != 90 || detail.MaxBackups != 0 {
				t.Fatalf("lost repository policy: %+v", detail.BackupTaskSummary)
			}
		}
	}
}
