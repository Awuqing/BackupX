package backup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileRestoreDirectoryRequiresExplicitDestinationOrSource(t *testing.T) {
	parent := t.TempDir()
	for _, target := range []string{"", "relative", parent + "/data/../other", parent + "/bad\x00path"} {
		if _, err := fileRestoreDirectory(TaskSpec{RestoreTargetPath: target}); err == nil {
			t.Errorf("accepted destination %q", target)
		}
	}
	resolved, err := fileRestoreDirectory(TaskSpec{SourcePath: "unused", SourcePaths: []string{filepath.Join(parent, "site")}})
	if err != nil || resolved != parent {
		t.Fatalf("expected source parent, got %q, %v", resolved, err)
	}
}

func TestRestoreRootReadOnlyCheckAndNestedCreate(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "存档", "recovery")
	if _, err := openRestoreRoot(dir, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing preflight path: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preflight created directories: %v", err)
	}
	root, err := openRestoreRoot(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	if err := root.WriteFile("file", []byte("restored"), 0o600); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "file")); err != nil || string(data) != "restored" {
		t.Fatalf("restore output: %s, %v", data, err)
	}
	if err := root.WriteFile("../outside", []byte("test"), 0o600); err == nil {
		t.Fatal("accepted a path outside the directory")
	}
}
