package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveLinkRelativePlacement(t *testing.T) {
	dst := t.TempDir()
	root, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	name := "site/assets/current"
	for _, bad := range []string{"", "/tmp/absolute", "../../../outside"} {
		if err := restoreArchiveLink(root, name, bad, false); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, target := range []string{"one", "../version"} {
		if err := restoreArchiveLink(root, name, target, false); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(filepath.Join(dst, name)); err != nil || got != filepath.FromSlash(target) {
			t.Fatalf("link = %q, %v", got, err)
		}
	}
	if files, err := os.ReadDir(filepath.Join(dst, "site", "assets")); err != nil || len(files) != 1 {
		t.Fatalf("staging files %v, %v", files, err)
	}
}

func TestFileRunnerSelectsLinkWithoutFollowingIt(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "v1"), "first")
	diffWrite(t, filepath.Join(src, "v2"), "second")
	current := filepath.Join(src, "current")
	if err := os.Symlink("v1", current); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "absolute"), filepath.Join(src, "outside")); err != nil {
		t.Fatal(err)
	}
	runner := NewFileRunner()
	spec := TaskSpec{Type: "file", Name: "site", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if entries := full.Manifest.index(); entries["site/current"].LinkTarget != "v1" || len(entries) != 4 {
		t.Fatalf("links %+v", entries)
	}
	if err := os.Remove(current); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("v2", current); err != nil {
		t.Fatal(err)
	}
	spec.Differential, spec.BaseManifest = true, *full.Manifest
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	for i, version := range []string{"v1", "v2"} {
		dst := filepath.Join(t.TempDir(), "restore")
		task := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: dst, SelectedPaths: []string{"site/current"}}
		chain := []string{full.ArtifactPath, diff.ArtifactPath}
		if err := runner.RestoreFiles(t.Context(), task, chain[:i+1], NopLogWriter{}); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(filepath.Join(dst, "site", "current")); err != nil || got != version {
			t.Fatalf("link %q, %v", got, err)
		}
		diffAssertAbsent(t, filepath.Join(dst, "site", version))
	}
}

func TestFileRunnerChainDiscardsSupersededLinks(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "target"), "base")
	for _, name := range []string{"gone", "replaced", "kept"} {
		if err := os.Symlink("target", filepath.Join(src, name)); err != nil {
			t.Fatal(err)
		}
	}
	runner := NewFileRunner()
	spec := TaskSpec{Type: "file", Name: "site", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"gone", "replaced"} {
		if err := os.Remove(filepath.Join(src, name)); err != nil {
			t.Fatal(err)
		}
	}
	diffWrite(t, filepath.Join(src, "replaced"), "changed")
	spec.Differential, spec.BaseManifest = true, *full.Manifest
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, fresh := range []bool{false, true} {
		dst := t.TempDir()
		if fresh {
			dst = filepath.Join(dst, "fresh")
		}
		task := TaskSpec{NewDirectoryOnly: fresh, RestoreTargetPath: dst}
		if err := runner.RestoreFiles(t.Context(), task, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(dst, "site", "gone")); !os.IsNotExist(err) {
			t.Errorf("fresh=%t: deleted symlink reappeared: %v", fresh, err)
		}
		diffAssertContent(t, filepath.Join(dst, "site", "replaced"), "changed")
		if got, err := os.Readlink(filepath.Join(dst, "site", "kept")); err != nil || got != "target" {
			t.Fatalf("unchanged link %q, %v", got, err)
		}
	}
}

func TestFileRunnerPreservesLiteralBackslashInLinkTarget(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("requires a filesystem where a backslash is part of a filename")
	}
	src := filepath.Join(t.TempDir(), "site")
	const target = "data\\draft"
	diffWrite(t, filepath.Join(src, target), "literal name")
	diffWrite(t, filepath.Join(src, "data", "draft"), "nested name")
	if err := os.Symlink(target, filepath.Join(src, "current")); err != nil {
		t.Fatal(err)
	}
	runner := NewFileRunner()
	result, err := runner.Run(t.Context(), TaskSpec{Type: "file", Name: "site", SourcePath: src, TempDir: t.TempDir()}, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "fresh")
	task := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: dst}
	if err := runner.Restore(t.Context(), task, result.ArtifactPath, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	diffAssertContent(t, filepath.Join(dst, "site", "current"), "literal name")
	entry := result.Manifest.index()["site/current"]
	if !entry.MatchesLinkTarget(target) || entry.MatchesLinkTarget("data/draft") {
		t.Fatalf("link target changed during verification: %q", entry.LinkTarget)
	}
}
