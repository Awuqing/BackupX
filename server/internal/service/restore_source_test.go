package service

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
)

func TestRestoreCoverageRequiresOneVerifiableObjectPerChainMember(t *testing.T) {
	full := model.BackupRecord{ID: 21, TaskID: 1, StorageTargetID: 5, Status: "success", StoragePath: "full", BackupKind: "full", FileSize: 12, Checksum: strings.Repeat("a", 64),
		StorageUploadResults: `[{"storageTargetId":7,"status":"success","storagePath":"full","fileSize":12},{"storageTargetId":10,"status":"failed","storagePath":"full","fileSize":12},{"storageTargetId":11,"status":"success","storagePath":"other","fileSize":12}]`}
	diff := model.BackupRecord{ID: 22, TaskID: 1, StorageTargetID: 5, Status: "success", StoragePath: "diff", BackupKind: "differential", BaseRecordID: 21, FileSize: 14, Checksum: strings.Repeat("b", 64)}
	copy := model.ReplicationRecord{BackupRecordID: 22, TaskID: 1, SourceTargetID: 5, DestTargetID: 7, Status: "success", StoragePath: "diff", FileSize: 14, Checksum: strings.ToUpper(diff.Checksum)}
	partial := copy
	partial.DestTargetID = 8
	chain := []model.BackupRecord{full, diff}
	coverage, err := restoreCoverage(chain, []model.ReplicationRecord{copy, copy, partial, partial})
	if err != nil || !maps.Equal(coverage, map[uint]int{7: 2, 8: 1}) {
		t.Fatalf("coverage %v %v", coverage, err)
	}
	for _, change := range []func(*model.ReplicationRecord){
		func(r *model.ReplicationRecord) { r.TaskID++ }, func(r *model.ReplicationRecord) { r.BackupRecordID++ },
		func(r *model.ReplicationRecord) { r.SourceTargetID++ }, func(r *model.ReplicationRecord) { r.Status = "running" },
		func(r *model.ReplicationRecord) { r.StoragePath = "wrong" }, func(r *model.ReplicationRecord) { r.FileSize++ },
		func(r *model.ReplicationRecord) { r.Checksum = full.Checksum },
	} {
		wrong := copy
		change(&wrong)
		got, err := restoreCoverage(chain, []model.ReplicationRecord{wrong})
		if err != nil || !maps.Equal(got, map[uint]int{7: 1}) {
			t.Fatalf("unrelated replica selected: %v %v", got, err)
		}
	}
	diff.StorageTargetID = 7
	if got, err := restoreCoverage([]model.BackupRecord{full, diff}, nil); err != nil || got[7] != 2 {
		t.Errorf("changed primary: %v %v", got, err)
	}
	for _, change := range []func(*model.BackupRecord){
		func(r *model.BackupRecord) { r.Checksum = "" }, func(r *model.BackupRecord) { r.Checksum = strings.Repeat("z", 64) },
		func(r *model.BackupRecord) { r.BackupKind = "repository" }, func(r *model.BackupRecord) { r.StoragePath = "../wrong" },
	} {
		wrong := full
		change(&wrong)
		if got, err := restoreCoverage([]model.BackupRecord{wrong, diff}, nil); err != nil || len(got) > 0 {
			t.Fatalf("unverifiable archive: %v %v", got, err)
		}
	}
}

func TestRestoreSourceRejectsRemoteOrUnknownWithoutDispatch(t *testing.T) {
	for _, remote := range []bool{true, false} {
		h := newRestoreTestHarness(t, remote)
		ctx := t.Context()
		full, err := h.execution.RunTaskByIDSync(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if options, err := h.service.ListSources(ctx, full.ID); err != nil || len(options) != 0 {
			t.Fatalf("unexpected options %v %v", options, err)
		}
		if _, err := h.service.StartWithOptions(ctx, full.ID, "operator", RestoreOptions{SourceTargetID: 42}); err == nil {
			t.Fatal("unavailable source accepted")
		}
		if len(h.dispatcher.snapshot()) > 0 {
			t.Fatal("unexpected remote dispatch")
		}
		if n, err := h.restores.Count(ctx); err != nil || n != 0 {
			t.Fatal("invalid source created restore record")
		}
	}
}

func TestRestoreFromSecondaryChecksBytesAndNeverFallsBack(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := t.Context()
	h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
	secondary := t.TempDir()
	cfg, err := h.service.cipher.EncryptJSON(map[string]string{"basePath": secondary})
	if err != nil {
		t.Fatal(err)
	}
	target := &model.StorageTarget{Name: "secondary", Type: "local_disk", Enabled: true, ConfigCiphertext: cfg}
	if err := h.service.targets.Create(ctx, target); err != nil {
		t.Fatal(err)
	}
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.StorageTargets = []model.StorageTarget{task.StorageTarget, *target}
	task.Encrypt = true
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	full, err := h.execution.RunTaskByIDSync(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if options, err := h.service.ListSources(ctx, full.ID); err != nil || len(options) != 1 || !options[0].Selectable || options[0].TargetID != target.ID {
		t.Fatalf("options %v %v", options, err)
	}
	dest := t.TempDir()
	action := RestoreOptions{SourceTargetID: target.ID, TargetPath: dest, SelectedPaths: []string{"source/index.html"}}
	path := filepath.Join(secondary, full.StoragePath)
	if err := os.WriteFile(path, []byte("bad copy"), 0600); err != nil {
		t.Fatal(err)
	}
	bad, err := h.service.StartWithOptions(ctx, full.ID, "operator", action)
	if err != nil || bad.Status != "failed" || !strings.Contains(bad.ErrorMessage, "完整性校验失败") {
		t.Fatalf("corrupt copy: %+v %v", bad, err)
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != 0 {
		t.Fatal("target written before verification")
	}
	original := filepath.Join(h.storageDir, full.StoragePath)
	content, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(original, original+".offline"); err != nil {
		t.Fatal(err)
	}
	got, err := h.service.StartWithOptions(ctx, full.ID, "operator", action)
	if err != nil || got.Status != "success" || got.SourceTargetID != target.ID || got.SourceTargetName != "secondary" {
		t.Fatalf("restore %v %v", got, err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "source", "index.html")); err != nil || string(data) != "hello-restore" {
		t.Fatalf("restored file: %q %v", data, err)
	}
	var queued func(context.Context)
	h.service.async = func(run func(context.Context)) bool { queued = run; return true }
	action.TargetPath = t.TempDir()
	pending, err := h.service.StartWithOptions(ctx, full.ID, "operator", action)
	if err != nil || queued == nil || pending.Status != "running" {
		t.Fatalf("queue: %+v %v", pending, err)
	}
	target.Enabled = false
	if err := h.service.targets.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
	queued(ctx)
	stopped, err := h.service.Get(ctx, pending.ID)
	if err != nil || stopped.Status != "failed" || !strings.Contains(stopped.ErrorMessage, "执行前") {
		t.Fatalf("queue: %+v %v", stopped, err)
	}
	if files, err := os.ReadDir(action.TargetPath); err != nil || len(files) != 0 {
		t.Fatal("wrote from disabled source")
	}
	if _, err := h.service.StartWithOptions(ctx, full.ID, "operator", action); err == nil {
		t.Fatal("disabled source accepted")
	}
}
