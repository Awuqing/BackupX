package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

func TestBackupOperationsDeclineSourceBeingRemoved(t *testing.T) {
	ctx := context.Background()
	_, _, _, _, records, _, _ := newExecutionTestServices(t)
	release := records.TryRemove(1)
	if release == nil {
		t.Fatal("cannot acquire deletion")
	}
	defer release()
	_, restoreErr := (&RestoreService{records: records}).Start(ctx, 1, "tester")
	_, verifyErr := (&VerificationService{records: records}).Start(ctx, 1, "quick", "tester")
	_, replicationErr := (&ReplicationService{records: records}).Start(ctx, 1, 2, "tester")
	for op, err := range map[string]error{"restore": restoreErr, "verify": verifyErr, "copy": replicationErr} {
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Status != 409 || appErr.Code != "BACKUP_RECORD_REMOVING" {
			t.Fatalf("%s accepted source or returned wrong error: %v", op, err)
		}
	}
}

func TestBackupRecordDetailReportsActualNodeAndManifest(t *testing.T) {
	execution, service, _, _, records, _, _ := newExecutionTestServices(t)
	ctx := context.Background()
	execution.SetClusterDependencies(&nodeRepoStub{nodes: []model.Node{{ID: 8, Name: "edge", OS: "windows"}, {ID: 9, Name: "master", IsLocal: true}}}, &fakeDispatcher{})
	for _, tc := range []struct {
		id    uint
		name  string
		local bool
		os    string
	}{{8, "edge", false, "windows"}, {9, "master", true, runtime.GOOS}, {0, "", true, runtime.GOOS}, {99, "", false, ""}} {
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
		if detail.NodeOS != tc.os {
			t.Errorf("node %d: got OS %q, want %q", tc.id, detail.NodeOS, tc.os)
		}
		if detail.TaskType != "file" || detail.StorageTargetType != "local_disk" || detail.NodeID != tc.id || detail.NodeName != tc.name || detail.NodeLocal != tc.local || detail.BaseRecordID != 3 || !detail.HasManifest {
			t.Fatalf("unexpected detail: %+v", detail)
		}
	}
}

func TestBackupRecordNodeOSSurvivesLegacyHeartbeat(t *testing.T) {
	ctx := t.Context()
	agent, _, records, _, node, _ := newAgentServicePoolTestHarness(t)
	nodes := NewNodeService(agent.nodeRepo, "test")
	execution := &BackupExecutionService{nodeRepo: agent.nodeRepo}
	details := NewBackupRecordService(records, execution, nil)
	for _, tc := range []struct{ reported, want string }{
		{"", ""}, {" windows ", "windows"}, {"", "windows"}, {"linux", "linux"},
	} {
		if err := nodes.Heartbeat(ctx, node.Token, "edge", "", "", tc.reported, ""); err != nil {
			t.Fatal(err)
		}
		detail, err := details.Get(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if detail.NodeOS != tc.want {
			t.Errorf("reported %q: got %q, want %q", tc.reported, detail.NodeOS, tc.want)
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

func TestDifferentialContentsShowActualChanges(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := context.Background()
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.BackupMode = model.BackupModeDifferential
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(h.sourceDir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("keep", "same")
	write("gone", "old")
	full, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || full.Status != "success" {
		t.Fatalf("full: %+v %v", full, err)
	}
	write("index.html", "updated")
	write("new", "added")
	if err := os.Remove(filepath.Join(h.sourceDir, "gone")); err != nil {
		t.Fatal(err)
	}
	service := NewBackupRecordService(h.records, h.execution, nil)
	diff, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || diff.Status != "success" || diff.BackupKind != model.BackupKindDifferential {
		t.Fatalf("diff: %+v %v", diff, err)
	}
	got, err := service.ListContents(ctx, diff.ID)
	if err != nil || got.BasedOnFull != 0 || got.Total != 4 || len(got.Entries) != 4 || got.Entries[0].Path != "source" || !got.Entries[0].IsDir {
		t.Fatalf("contents: %+v %v", got, err)
	}
	for i, want := range []BackupContentEntry{{Path: "source/index.html", Size: 7}, {Path: "source/keep", Size: 4}, {Path: "source/new", Size: 5}} {
		if got.Entries[i+1] != want {
			t.Fatalf("got %+v, want %+v", got.Entries[i+1], want)
		}
	}
	before, err := service.ListContents(ctx, full.ID)
	if err != nil || len(before.Entries) != 4 || !before.Entries[0].IsDir || before.Entries[1].Path != "source/gone" {
		t.Fatalf("modified baseline: %+v %v", before, err)
	}
}

func TestBackupPageAndDetailDistinguishPartialWrites(t *testing.T) {
	ctx := t.Context()
	_, service, _, _, records, _, _ := newExecutionTestServices(t)
	record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", StorageUploadResults: `[{"status":"success","storageTargetId":1},{"status":"failed","storageTargetId":2,"error":"offline"},{"status":"success","storageTargetId":3}]`}
	if err := records.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	page, err := service.Page(ctx, BackupRecordListInput{PartialOnly: true}, 1, 10)
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatalf("page: %+v %v", page, err)
	}
	summary := page.Items[0]
	if summary.Status != "success" || summary.UploadedTargets != 2 || summary.FailedTargets != 1 {
		t.Fatalf("summary: %+v", summary)
	}
	detail, err := service.Get(ctx, record.ID)
	if err != nil || detail.UploadedTargets != 2 || detail.FailedTargets != 1 || len(detail.StorageUploadResults) != 3 || detail.StorageUploadResults[1].Error != "offline" {
		t.Fatalf("detail: %+v %v", detail, err)
	}
	for _, raw := range []string{"", "broken", `[{"status":"success"},0]`} {
		if got := toBackupRecordSummary(&model.BackupRecord{StorageUploadResults: raw}); got.UploadedTargets != 0 || got.FailedTargets != 0 {
			t.Fatalf("invalid results reported for %q", raw)
		}
	}
}
