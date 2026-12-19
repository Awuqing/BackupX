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

func TestDifferentialContentsAndRestoreRequireUsableBase(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()
	service := NewBackupRecordService(h.records, h.execution, nil)
	base := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, StoragePath: "full.tar", Status: "success", BackupKind: model.BackupKindFull, Manifest: `{"entries":[{"p":"content"}]}`}
	if err := h.records.Create(ctx, base); err != nil {
		t.Fatal(err)
	}
	diff := model.BackupRecord{TaskID: 1, StorageTargetID: 1, StoragePath: "diff.tar", Status: "success", BackupKind: model.BackupKindDifferential, BaseRecordID: base.ID}
	if err := h.records.Create(ctx, &diff); err != nil {
		t.Fatal(err)
	}
	got, err := service.ListContents(ctx, diff.ID)
	if err != nil || got.BasedOnFull != base.ID || got.Total != 1 || got.Entries[0].Path != "content" {
		t.Fatalf("legacy manifest: %+v %v", got, err)
	}
	for _, tc := range []struct{ base, task, node uint }{{0, 1, 0}, {999, 1, 0}, {base.ID, 2, 0}, {base.ID, 1, 2}, {diff.ID, 1, 0}} {
		bad := diff
		bad.ID, bad.BaseRecordID, bad.TaskID, bad.NodeID = 0, tc.base, tc.task, tc.node
		if err := h.records.Create(ctx, &bad); err != nil {
			t.Fatal(err)
		}
		if _, err := service.ListContents(ctx, bad.ID); err == nil {
			t.Fatalf("browsed invalid baseline: %+v", tc)
		}
		if _, err := h.service.buildRestoreChain(ctx, &bad); err == nil {
			t.Fatalf("accepted invalid restore chain: %+v", tc)
		}
	}
}
