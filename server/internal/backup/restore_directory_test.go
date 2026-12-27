package backup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestExclusiveFileRestoreDirectory(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "恢复", "取回")
	if err := ValidateNewRestoreDirectory(target); err != nil {
		t.Fatal(err)
	}
	diffAssertAbsent(t, filepath.Dir(target))
	if _, err := openFileRestoreRoot(TaskSpec{NewDirectoryOnly: true, SourcePath: base}); err == nil {
		t.Fatal("fell back to original directory")
	}

	task := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: target}
	results := make(chan error, 2)
	for range 2 {
		go func() {
			root, err := openFileRestoreRoot(task)
			if err == nil {
				err = errors.Join(root.WriteFile("file", []byte("once"), 0o600), root.Close())
			}
			results <- err
		}()
	}
	success, conflict := 0, 0
	for range 2 {
		if err := <-results; err == nil {
			success++
		} else if errors.Is(err, os.ErrExist) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("results: success=%d conflict=%d", success, conflict)
	}
	for _, path := range []string{target, filepath.Join(target, "file"), base, filepath.Dir(base)} {
		if err := ValidateNewRestoreDirectory(path); !errors.Is(err, os.ErrExist) {
			t.Fatalf("preflight accepted %q: %v", path, err)
		}
	}
	diffAssertContent(t, filepath.Join(target, "file"), "once")
}

func TestExclusiveFileRestoreUsesOneRootForDifferential(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "keep"), "keep")
	diffWrite(t, filepath.Join(src, "delete"), "gone")
	spec := TaskSpec{Name: "web", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(src, "delete")); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(src, "new"), "added")
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "review")
	restore := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: dst, SelectedPaths: []string{"site"}}
	paths := []string{full.ArtifactPath, diff.ArtifactPath}
	if err := runner.RestoreFiles(t.Context(), restore, paths, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	diffAssertContent(t, filepath.Join(dst, "site", "keep"), "keep")
	diffAssertContent(t, filepath.Join(dst, "site", "new"), "added")
	diffAssertAbsent(t, filepath.Join(dst, "site", "delete"))
	diffWrite(t, filepath.Join(dst, "site", "new"), "reviewed")
	if err := runner.RestoreFiles(t.Context(), restore, paths, NopLogWriter{}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("reused an existing target: %v", err)
	}
	diffAssertContent(t, filepath.Join(dst, "site", "new"), "reviewed")
}

func TestExclusiveFileRestoreTypeChanges(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "tree", "was-file"), "old")
	diffWrite(t, filepath.Join(src, "tree", "was-dir", "old"), "old")
	diffWrite(t, filepath.Join(src, "tree", "stay"), "keep")
	diffWrite(t, filepath.Join(src, "outside"), "no")
	spec := TaskSpec{Name: "type-switch", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"was-file", "was-dir/old", "was-dir"} {
		if err := os.Remove(filepath.Join(src, "tree", name)); err != nil {
			t.Fatal(err)
		}
	}
	diffWrite(t, filepath.Join(src, "tree", "was-file", "new"), "nested")
	diffWrite(t, filepath.Join(src, "tree", "was-dir"), "flat")
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "restored")
	target := TaskSpec{RestoreTargetPath: dst, NewDirectoryOnly: true, SelectedPaths: []string{"site/tree"}}
	if err := runner.RestoreFiles(t.Context(), target, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	diffAssertContent(t, filepath.Join(dst, "site", "tree", "was-file", "new"), "nested")
	diffAssertContent(t, filepath.Join(dst, "site", "tree", "was-dir"), "flat")
	diffAssertContent(t, filepath.Join(dst, "site", "tree", "stay"), "keep")
	diffAssertAbsent(t, filepath.Join(dst, "site", "outside"))
}

func TestExclusiveFileRestoreFinalizesDirectoryAfterBaselineChildren(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	parent := filepath.Join(src, "docs")
	diffWrite(t, filepath.Join(parent, "nested", "keep"), "baseline")
	runner := NewFileRunner()
	spec := TaskSpec{Name: "docs", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o550); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "out")
	restored := filepath.Join(dst, "site", "docs")
	t.Cleanup(func() {
		for _, dir := range []string{parent, restored} {
			if err := os.Chmod(dir, 0o750); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Error(err)
			}
		}
	})
	stamp := time.Unix(1761734500, 300000000)
	if err := os.Chtimes(parent, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	restore := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: dst}
	if err := runner.RestoreFiles(t.Context(), restore, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	diffAssertContent(t, filepath.Join(restored, "nested", "keep"), "baseline")
	info, err := os.Stat(restored)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != observedPermissions(t, parent) || !info.ModTime().Equal(stamp) {
		t.Fatalf("directory metadata = %s %s", info.Mode(), info.ModTime())
	}
}

func TestExclusiveFileRestoreRejectsMissingSelectedEntry(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "present"), "file")
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), TaskSpec{Name: "test", Type: "file", SourcePath: src, TempDir: t.TempDir()}, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	target := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: filepath.Join(t.TempDir(), "out"), SelectedPaths: []string{"site/present", "site/absent"}}
	if err := runner.Restore(t.Context(), target, full.ArtifactPath, NopLogWriter{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing entry reported success: %v", err)
	}
	diffAssertContent(t, filepath.Join(target.RestoreTargetPath, "site", "present"), "file")
}

func TestFileRunnerMergeDefersNewDirectoryPermissions(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	private := filepath.Join(src, "private")
	diffWrite(t, filepath.Join(private, "report"), "baseline")
	diffWrite(t, filepath.Join(src, "obsolete", "old"), "removed")
	dst := t.TempDir()
	restored := filepath.Join(dst, "site", "private")
	if err := os.Mkdir(filepath.Join(dst, "site"), 0o700); err != nil {
		t.Fatal(err)
	}
	existingMode := observedPermissions(t, filepath.Join(dst, "site"))
	if err := os.Chmod(private, 0o550); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, dir := range []string{private, restored} {
			if err := os.Chmod(dir, 0o750); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Error(err)
			}
		}
	})
	runner := NewFileRunner()
	spec := TaskSpec{Name: "docs", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src, "obsolete")); err != nil {
		t.Fatal(err)
	}
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.RestoreFiles(t.Context(), TaskSpec{RestoreTargetPath: dst}, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	diffAssertContent(t, filepath.Join(restored, "report"), "baseline")
	diffAssertAbsent(t, filepath.Join(dst, "site", "obsolete"))
	for name, mode := range map[string]os.FileMode{filepath.Join(dst, "site"): existingMode, restored: observedPermissions(t, private)} {
		if info, err := os.Stat(name); err != nil || info.Mode().Perm() != mode {
			t.Fatalf("mode %s = %v, %v", name, info, err)
		}
	}
}
