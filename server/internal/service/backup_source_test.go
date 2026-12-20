package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
)

func TestBackupSourceContainsNoLoginOrConnectionConfig(t *testing.T) {
	for _, tc := range []struct{ kind, extra, want string }{
		{"mongodb", "", "sales"},
		{"pgsql", "", "postgresql"},
		{"sqlite", "", "ledger.db"},
		{"file", "", "/data/second"},
		{"saphana", `{"backupLevel":"incremental","password":"private"}`, "incremental"},
		{"saphana", `{"backupType":"log"}`, `"hanaKind":"log"`},
		{"saphana", `{}`, `"hanaKind":"full"`},
	} {
		task := &model.BackupTask{Type: tc.kind, DBHost: "private", DBPasswordCiphertext: "private", DBUser: "private", DBName: "sales", DBPath: "/srv/ledger.db", SourcePaths: `["/data/first","/data/second"]`, ExtraConfig: tc.extra}
		raw, err := captureBackupSource(task)
		if err != nil || !strings.Contains(raw, tc.want) || strings.Contains(raw, "private") {
			t.Fatalf("bad snapshot for %s: %v", tc.kind, err)
		}
		if tc.kind != "file" && strings.Contains(raw, "/data/") || tc.kind != "sqlite" && strings.Contains(raw, "ledger.db") {
			t.Fatalf("unrelated paths captured for %s", tc.kind)
		}
	}
	if src, err := readBackupSource(&model.BackupRecord{}); err != nil || src != nil {
		t.Fatal("legacy record inferred a source")
	}
	for _, raw := range []string{"malformed", "{}", "null"} {
		if _, err := readBackupSource(&model.BackupRecord{SourceSnapshot: raw}); err == nil {
			t.Fatal("invalid source treated as legacy")
		}
	}
}

func TestBackupSourceSurvivesTaskEdit(t *testing.T) {
	s, records, tasks, _, _, source, _ := newExecutionTestServices(t)
	ctx := t.Context()
	first, err := s.RunTaskByIDSync(ctx, 1)
	if err != nil || first.Status != "success" {
		t.Fatalf("backup: %+v %v", first, err)
	}
	task, err := tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.Type = "mongodb"
	task.DBName = "other"
	if err := tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	detail, err := records.Get(ctx, first.ID)
	if err != nil || detail.TaskType != "file" || detail.Source == nil || len(detail.Source.SourcePaths) != 1 || detail.Source.SourcePaths[0] != source {
		t.Fatalf("backup source: %+v %v", detail, err)
	}
}

func TestRestoreSourceRequiresMatchingDatabaseBeforeDispatch(t *testing.T) {
	for _, tc := range []struct{ from, to, db, extra, code string }{
		{"mysql", "postgresql", "sales", "", "RESTORE_TYPE_CHANGED"},
		{"mongodb", "mongodb", "other", "", "RESTORE_DATABASE_CHANGED"},
		{"postgresql", "postgresql", "sales,archive", "", "RESTORE_DATABASE_CHANGED"},
		{"saphana", "saphana", "sales", `{"backupLevel":"incremental"}`, "RESTORE_HANA_FULL_REQUIRED"},
		{"saphana", "saphana", "sales", `{"backupType":"log"}`, "RESTORE_HANA_FULL_REQUIRED"},
	} {
		t.Run(tc.from+"-"+tc.to, func(t *testing.T) {
			ctx := t.Context()
			h := newRestoreTestHarness(t, true)
			task, err := h.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := captureBackupSource(&model.BackupTask{Type: tc.from, DBName: "sales", ExtraConfig: tc.extra})
			if err != nil {
				t.Fatal(err)
			}
			record := &model.BackupRecord{TaskID: 1, StorageTargetID: 1, NodeID: task.NodeID, Status: "success", SourceSnapshot: raw, StoragePath: "archive"}
			if err := h.records.Create(ctx, record); err != nil {
				t.Fatal(err)
			}
			task.Type, task.DBName = tc.to, tc.db
			task.DBPasswordCiphertext = "invalid"
			if err := h.tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			detail, err := h.service.Start(ctx, record.ID, "operator")
			var appErr *apperror.AppError
			if detail != nil || !errors.As(err, &appErr) || appErr.Code != tc.code || len(h.dispatcher.snapshot()) != 0 {
				t.Fatalf("unexpected restore: %+v %v", detail, err)
			}
			if count, err := h.restores.Count(ctx); err != nil || count != 0 {
				t.Fatalf("unexpected jobs: %d %v", count, err)
			}
		})
	}
}

func TestRestoreSourceKeepsLegacyRecordsAndKnownFormatsSeparate(t *testing.T) {
	now := time.Now().UTC()
	task := &model.BackupTask{Type: "mysql", DBName: "sales, inventory"}
	record := &model.BackupRecord{StartedAt: now, FileName: "archive.sql", StoragePath: backup.BuildStorageKey("postgresql", now, "archive.sql")}
	if checkRestoreSource(record, task, false) == nil {
		t.Fatal("recognized old engine mismatch ignored")
	}
	record.StoragePath = "custom/archive.sql"
	if err := checkRestoreSource(record, task, false); err != nil {
		t.Fatal(err)
	}
	record.SourceSnapshot = `{"type":"mysql","dbName":"sales,inventory"}`
	if err := checkRestoreSource(record, task, false); err != nil {
		t.Fatal(err)
	}
	record.SourceSnapshot = `{"type":"mysql"}`
	if checkRestoreSource(record, task, false) == nil {
		t.Fatal("accepted missing original database")
	}
}

func TestRestoreRequiresExplicitAlternateWhenPathMoved(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := t.Context()
	h.service.async = func(job func(context.Context)) bool { job(ctx); return true }
	record, err := h.execution.RunTaskByIDSync(ctx, 1)
	if err != nil || record.Status != "success" {
		t.Fatalf("backup failed: %v", err)
	}
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.SourcePath = filepath.Join(t.TempDir(), "moved")
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if detail, err := h.service.Start(ctx, record.ID, "operator"); detail != nil || err == nil {
		t.Fatal("restored into edited location")
	}
	alternate := t.TempDir()
	if _, err := h.service.StartSelective(ctx, record.ID, nil, alternate, "operator"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(alternate, filepath.Base(h.sourceDir), "index.html")); err != nil {
		t.Fatal(err)
	}
}

func TestDifferentialStartsNewBaselineWhenRootChanges(t *testing.T) {
	h := newRestoreTestHarness(t, false)
	ctx := t.Context()
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	task.BackupMode = model.BackupModeDifferential
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	run := func() *BackupRecordDetail {
		t.Helper()
		item, err := h.execution.RunTaskByIDSync(ctx, 1)
		if err != nil || item.Status != "success" {
			t.Fatalf("backup: %+v %v", item, err)
		}
		return item
	}
	first := run()
	// 新旧目录同名，归档内的相对路径也完全相同。
	task.SourcePath = filepath.Join(t.TempDir(), filepath.Base(h.sourceDir))
	if err := os.MkdirAll(task.SourcePath, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(task.SourcePath, "index.html"), []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.tasks.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	fresh := run()
	diff := run()
	if fresh.BackupKind != "full" || fresh.BaseRecordID != 0 || diff.BaseRecordID != fresh.ID {
		t.Fatalf("invalid baselines: %+v %+v", fresh, diff)
	}
	record, err := h.records.FindByID(ctx, diff.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadBackupChain(ctx, h.records, record); err != nil {
		t.Fatal(err)
	}
	record.BaseRecordID = first.ID
	if _, err := loadBackupChain(ctx, h.records, record); err == nil {
		t.Fatal("accepted a different source root")
	}
}
