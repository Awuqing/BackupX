package service

import "testing"

func importable(name string, parents ...string) ExportedTask {
	return ExportedTask{Name: name, Type: "file", SourcePath: "/site", StorageTargetNames: []string{"local"}, DependsOnTaskNames: parents}
}

func TestImportPreservesOrderWithoutPartialDependencyUpdates(t *testing.T) {
	ctx := t.Context()
	s := newTaskTransfer(t, "local")
	payload := ExportPayload{Version: "v1", Tasks: []ExportedTask{
		importable("leaf", "middle"), importable("root"), importable("middle", "root"),
		importable("cycle-a", "cycle-b"), importable("cycle-b", "cycle-a"), importable("orphan", "missing"),
		importable("dup"), importable(" dup "), importable(""), importable("linked", "dup"),
	}}
	results, err := s.Import(ctx, payload)
	if err != nil || len(results) != len(payload.Tasks) {
		t.Fatalf("results: %+v, %v", results, err)
	}
	for i, r := range results {
		if r.Position != i+1 || r.Success != (i < 3) || (i >= 3 && r.Error == "") {
			t.Fatalf("result %d: %+v", i, r)
		}
	}
	detail, err := s.tasks.Get(ctx, results[0].TaskID)
	if err != nil || len(detail.DependsOnTaskIDs) != 1 || detail.DependsOnTaskIDs[0] != results[2].TaskID || detail.RetentionDays != 30 || detail.MaxBackups != 10 {
		t.Fatalf("bad dependencies or defaults: %+v, %v", detail, err)
	}
	if count, err := s.taskRepo.Count(ctx); err != nil || count != 3 {
		t.Fatalf("created invalid tasks: %d, %v", count, err)
	}
	again, err := s.Import(ctx, ExportPayload{Tasks: []ExportedTask{importable("leaf", "root"), importable("new", "root")}})
	if err != nil || !again[0].Skipped || !again[1].Success {
		t.Fatalf("retry: %+v, %v", again, err)
	}
	unchanged, err := s.tasks.Get(ctx, results[0].TaskID)
	if err != nil || len(unchanged.DependsOnTaskIDs) != 1 || unchanged.DependsOnTaskIDs[0] != results[2].TaskID {
		t.Fatal("changed an existing task")
	}
}

func TestImportDoesNotDropNodeStorageOrFailedUpstream(t *testing.T) {
	ctx := t.Context()
	s := newTaskTransfer(t, "local")
	rows := []ExportedTask{importable("node"), importable("storage"), importable("replica"), importable("leaf", "node"), importable("mode"), importable("ok")}
	rows[0].NodeName = "gone"
	rows[1].StorageTargetNames = []string{"local", "gone"}
	rows[2].ReplicationTargetNames = []string{"offsite"}
	rows[4].BackupMode = "unknown"
	results, err := s.Import(ctx, ExportPayload{Tasks: rows})
	if err != nil || len(results) != 6 || !results[5].Success {
		t.Fatalf("results: %+v, %v", results, err)
	}
	for _, r := range results[:5] {
		if r.Success || r.Error == "" {
			t.Fatalf("created incomplete task: %+v", r)
		}
	}
	if count, err := s.taskRepo.Count(ctx); err != nil || count != 1 {
		t.Fatalf("unexpected task count: %d, %v", count, err)
	}
	if _, err := s.Import(ctx, ExportPayload{Version: "v100", Tasks: rows}); err == nil {
		t.Fatal("accepted future format")
	}
}
