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
		if err := restoreArchiveLink(root, name, bad, false, nil, nil); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, target := range []string{"one", "../version"} {
		if err := restoreArchiveLink(root, name, target, false, nil, nil); err != nil {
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

// 未获差异归档授权的链接（例如全量归档中的链接）不得替换旧目录。
func TestRestoreArchiveLinkWithoutTypeChangeKeepsDirectory(t *testing.T) {
	dst := t.TempDir()
	root, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	dir := filepath.Join("site", "latest")
	if err := root.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := restoreArchiveLink(root, "site/latest", "version", false, nil, nil); err == nil {
		t.Fatal("replaced directory without type-change permission")
	}
	info, statErr := root.Lstat(dir)
	if statErr != nil || !info.IsDir() {
		t.Fatalf("directory touched: %v %v", info, statErr)
	}
}

// 差异归档授权的链接也只有在删除清单覆盖旧目录全部内容时才允许替换。
func TestRestoreArchiveLinkRejectsDirectoryWithUnlistedContent(t *testing.T) {
	dst := t.TempDir()
	dir := filepath.Join(dst, "site", "latest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	allowed := map[string]struct{}{filepath.Join("site", "latest", "gone.txt"): {}}
	if err := restoreArchiveLink(root, "site/latest", "version", true, allowed, nil); err == nil {
		t.Fatal("replaced directory holding content outside the deletion set")
	}
	info, statErr := root.Lstat(filepath.Join("site", "latest"))
	if statErr != nil || !info.IsDir() {
		t.Fatalf("directory touched: %v %v", info, statErr)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "keep.txt")); err != nil || string(data) != "keep" {
		t.Fatalf("user file lost: %q %v", data, err)
	}
}

// 回归：全量归档中的链接不得因为链中另有差异归档就获得目录替换权限。
func TestRestoreChainLinkFromFullArchiveRejectsDirectoryEvenWithDelta(t *testing.T) {
	if err := os.Symlink("target", filepath.Join(t.TempDir(), "probe")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "version"), "v1")
	if err := os.Symlink("version", filepath.Join(src, "latest")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	runner := NewFileRunner()
	spec := TaskSpec{Name: "site", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	// 差异只新增无关文件；site/latest 的链接来自全量归档。
	diffWrite(t, filepath.Join(src, "unrelated.txt"), "new")
	spec.Differential, spec.BaseManifest = true, *full.Manifest
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mergeDst, "site", "latest"), 0o755); err != nil {
		t.Fatal(err)
	}
	err = runner.RestoreFiles(t.Context(), TaskSpec{RestoreTargetPath: mergeDst}, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{})
	if err == nil {
		t.Fatal("link from the full archive replaced a directory because a later delta existed")
	}
	info, statErr := os.Lstat(filepath.Join(mergeDst, "site", "latest"))
	if statErr != nil || !info.IsDir() {
		t.Fatalf("existing directory lost: %v %v", info, statErr)
	}
	diffAssertContent(t, filepath.Join(mergeDst, "site", "unrelated.txt"), "new")
}

// 差异归档中的链接在删除清单覆盖旧目录全部子项时仍可替换该目录。
func TestRestoreDeltaLinkReplacesDirectoryCoveredByDeletions(t *testing.T) {
	if err := os.Symlink("target", filepath.Join(t.TempDir(), "probe")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "version"), "v1")
	diffWrite(t, filepath.Join(src, "latest", "old.txt"), "old")
	runner := NewFileRunner()
	spec := TaskSpec{Name: "site", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	// 源目录 latest 由目录变为指向 version 的符号链接，差异归档声明删除其旧子项。
	if err := os.RemoveAll(filepath.Join(src, "latest")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("version", filepath.Join(src, "latest")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	spec.Differential, spec.BaseManifest = true, *full.Manifest
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	err = runner.RestoreFiles(t.Context(), TaskSpec{RestoreTargetPath: mergeDst}, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{})
	if err != nil {
		t.Fatalf("delta link restore failed: %v", err)
	}
	got, readErr := os.Readlink(filepath.Join(mergeDst, "site", "latest"))
	if readErr != nil || got != "version" {
		t.Fatalf("expected site/latest -> version, got %q, %v", got, readErr)
	}
}

// 回归：含嵌套目录的目录→符号链接转换应正常完成，嵌套目录元数据随子树一起清理。
func TestRestoreDeltaLinkReplacesNestedDirectory(t *testing.T) {
	if err := os.Symlink("target", filepath.Join(t.TempDir(), "probe")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "target"), "v1")
	diffWrite(t, filepath.Join(src, "x", "nested", "child"), "old")
	runner := NewFileRunner()
	spec := TaskSpec{Name: "site", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src, "x")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(src, "x")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	spec.Differential, spec.BaseManifest = true, *full.Manifest
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	err = runner.RestoreFiles(t.Context(), TaskSpec{RestoreTargetPath: mergeDst}, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{})
	if err != nil {
		t.Fatalf("nested dir -> link restore failed: %v", err)
	}
	got, readErr := os.Readlink(filepath.Join(mergeDst, "site", "x"))
	if readErr != nil || got != "target" {
		t.Fatalf("expected site/x -> target, got %q, %v", got, readErr)
	}
}
