package backup

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type captureLogLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *captureLogLines) WriteLine(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
}

func (l *captureLogLines) contains(substr string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if strings.Contains(line, substr) {
			return true
		}
	}
	return false
}

func TestRepositoryPlanSkipsExternalChildSymlinksAndRejectsExternalRootSymlink(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	source := filepath.Join(base, "site")
	outside := filepath.Join(base, "outside.txt")
	diffWrite(t, outside, "external")
	diffWrite(t, filepath.Join(source, "data.txt"), "payload")

	if err := os.Symlink("data.txt", filepath.Join(source, "inside_link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(source, "abs_link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../outside.txt", filepath.Join(source, "escape_link")); err != nil {
		t.Fatal(err)
	}

	store := NewRepositoryStore(nil)
	logs := &captureLogLines{}
	task := TaskSpec{
		ID:          7,
		Name:        "site",
		Type:        "file",
		SourcePath:  source,
		TempDir:     t.TempDir(),
		Compression: "none",
		StartedAt:   time.Now().UTC(),
	}
	plan, err := store.BuildPlan(ctx, task, logs)
	if err != nil {
		t.Fatalf("BuildPlan failed on external child symlinks: %v", err)
	}
	defer func() {
		if closeErr := plan.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()

	entries := plan.Manifest.index()
	if _, ok := entries["site/data.txt"]; !ok {
		t.Fatalf("missing regular file in manifest: %+v", entries)
	}
	if got := entries["site/inside_link"].LinkTarget; got != "data.txt" {
		t.Fatalf("missing or wrong internal symlink in manifest: %q", got)
	}
	if _, ok := entries["site/abs_link"]; ok {
		t.Fatal("absolute external symlink should have been skipped")
	}
	if _, ok := entries["site/escape_link"]; ok {
		t.Fatal("escaping relative symlink should have been skipped")
	}
	if !logs.contains("site/abs_link") || !logs.contains("site/escape_link") {
		t.Fatalf("expected skip warnings for external symlinks, got logs: %v", logs.lines)
	}

	// Verify upload + restore round-trip succeeds cleanly.
	provider := newMemoryRepositoryProvider()
	key := store.SnapshotKey(task.ID, 1, task.StartedAt)
	uploaded, err := store.Upload(ctx, provider, plan, key)
	if err != nil {
		t.Fatalf("Upload failed: %v", err)
	}
	restoreDir := filepath.Join(t.TempDir(), "restored")
	restoreTask := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: restoreDir}
	if err := store.Restore(ctx, provider, key, uploaded.Checksum, restoreTask, NopLogWriter{}); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	diffAssertContent(t, filepath.Join(restoreDir, "site", "data.txt"), "payload")
	if got, err := os.Readlink(filepath.Join(restoreDir, "site", "inside_link")); err != nil || got != "data.txt" {
		t.Fatalf("restored internal symlink = %q, err = %v", got, err)
	}
	diffAssertAbsent(t, filepath.Join(restoreDir, "site", "abs_link"))
	diffAssertAbsent(t, filepath.Join(restoreDir, "site", "escape_link"))

	// An explicit root sourcePath pointing outside the archive must still fail.
	rootLink := filepath.Join(base, "root_escape")
	if err := os.Symlink(outside, rootLink); err != nil {
		t.Fatal(err)
	}
	rootTask := TaskSpec{ID: 8, Name: "root_escape", Type: "file", SourcePath: rootLink, TempDir: t.TempDir(), Compression: "none"}
	if _, err := store.BuildPlan(ctx, rootTask, NopLogWriter{}); err == nil {
		t.Fatal("expected BuildPlan to reject explicit external symlink sourcePath")
	}
}
