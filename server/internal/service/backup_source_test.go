package service

import (
	"strings"
	"testing"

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
