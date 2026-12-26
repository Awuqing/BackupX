package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"backupx/server/internal/model"
)

func TestNewDirectoryRestoreOnlyWritesSelectedFiles(t *testing.T) {
	for _, mode := range []string{model.BackupModeFull, model.BackupModeDifferential, model.BackupModeRepository} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			h := newRestoreTestHarness(t, false)
			task, err := h.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			task.BackupMode = mode
			if err := h.tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(h.sourceDir, "ignore"), []byte("unrelated"), 0o600); err != nil {
				t.Fatal(err)
			}
			record, err := h.execution.RunTaskByIDSync(ctx, 1)
			if err != nil || record.Status != "success" {
				t.Fatalf("backup: %+v, %v", record, err)
			}
			if mode == model.BackupModeDifferential {
				record, err = h.execution.RunTaskByIDSync(ctx, 1)
				if err != nil || record.BackupKind != model.BackupKindDifferential || record.Status != "success" {
					t.Fatalf("diff: %+v, %v", record, err)
				}
			}
			h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
			options := RestoreOptions{NewDirectoryOnly: true, SelectedPaths: []string{"source/index.html"}}
			_, err = h.service.StartWithOptions(ctx, record.ID, "tester", options)
			requireFileError(t, err, "RESTORE_NEW_DIRECTORY_REQUIRED")
			options.TargetPath = filepath.Join(t.TempDir(), "restore")
			detail, err := h.service.StartWithOptions(ctx, record.ID, "tester", options)
			if err != nil || detail.Status != "success" || detail.SelectedPathCount != 1 || !detail.NewDirectoryOnly {
				t.Fatalf("restore: %+v, %v", detail, err)
			}
			dir := filepath.Join(options.TargetPath, "source")
			if data, err := os.ReadFile(filepath.Join(dir, "index.html")); err != nil || string(data) != "hello-restore" {
				t.Fatalf("restored file: %q, %v", data, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "ignore")); !os.IsNotExist(err) {
				t.Fatalf("unexpected selection: %v", err)
			}
			_, err = h.service.StartWithOptions(ctx, record.ID, "tester", options)
			requireFileError(t, err, "RESTORE_DIRECTORY_EXISTS")
			list, err := h.service.List(ctx, RestoreRecordListInput{})
			if err != nil || len(list) != 1 || !list[0].NewDirectoryOnly || list[0].SelectedPathCount != 1 {
				t.Fatalf("audit metadata: %+v, %v", list, err)
			}
		})
	}
}

func TestNewDirectoryClaimedWhileQueuedIsNotOverwritten(t *testing.T) {
	ctx := t.Context()
	h := newRestoreTestHarness(t, false)
	record, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || record.Status != "success" {
		t.Fatalf("backup: %+v, %v", record, err)
	}
	var pending func(context.Context)
	h.service.async = func(job func(context.Context)) bool { pending = job; return true }
	dest := filepath.Join(t.TempDir(), "queued")
	detail, err := h.service.StartWithOptions(ctx, record.ID, "tester", RestoreOptions{TargetPath: dest, NewDirectoryOnly: true})
	if err != nil || pending == nil {
		t.Fatalf("queue: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dest, "source"), 0o700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dest, "source", "index.html")
	if err := os.WriteFile(name, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	pending(ctx)
	got, err := h.service.Get(ctx, detail.ID)
	if err != nil || got.Status != "failed" {
		t.Fatalf("late conflict: %+v, %v", got, err)
	}
	if data, err := os.ReadFile(name); err != nil || string(data) != "existing" {
		t.Fatalf("overwritten: %q, %v", data, err)
	}
}
