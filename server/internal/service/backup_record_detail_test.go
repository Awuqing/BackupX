package service

import (
	"context"
	"testing"

	"backupx/server/internal/model"
)

func TestBackupRecordDetailReportsActualNodeAndManifest(t *testing.T) {
	execution, service, _, _, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	execution.SetClusterDependencies(&nodeRepoStub{nodes: []model.Node{{ID: 8, Name: "edge"}, {ID: 9, Name: "master", IsLocal: true}}}, &fakeDispatcher{})
	for _, tc := range []struct {
		id    uint
		name  string
		local bool
	}{{8, "edge", false}, {9, "master", true}, {0, "", true}, {99, "", false}} {
		record := &model.BackupRecord{
			TaskID: 1, StorageTargetID: 1, NodeID: tc.id, Status: "success", BackupKind: model.BackupKindDifferential,
			BaseRecordID: 3, Manifest: "{}",
		}
		if err := records.Create(ctx, record); err != nil {
			t.Fatal(err)
		}
		detail, err := service.Get(ctx, record.ID)
		if err != nil {
			t.Fatal(err)
		}
		if detail.TaskType != "file" || detail.StorageTargetType != "local_disk" || detail.NodeID != tc.id || detail.NodeName != tc.name || detail.NodeLocal != tc.local || detail.BaseRecordID != 3 || !detail.HasManifest {
			t.Fatalf("unexpected detail: %+v", detail)
		}
	}
}
