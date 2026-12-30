package backup

import (
	"archive/tar"
	"context"
	"os"
	"path/filepath"
	"testing"
)

type bufferWriter struct{ lines []string }

func (w *bufferWriter) WriteLine(message string) { w.lines = append(w.lines, message) }

func TestFileRunnerRunAndRestore(t *testing.T) {
	tempDir := t.TempDir()
	sourceDir := filepath.Join(tempDir, "site")
	if err := os.MkdirAll(filepath.Join(sourceDir, "node_modules"), 0o755); err != nil {
		t.Fatalf("MkdirAll returned error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte("ok"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "app.log"), []byte("skip"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "node_modules", "pkg.json"), []byte("skip-dir"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	runner := NewFileRunner()
	writer := &bufferWriter{}
	result, err := runner.Run(context.Background(), TaskSpec{Name: "site files", Type: "file", SourcePath: sourceDir, ExcludePatterns: []string{"*.log", "node_modules"}}, writer)
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	archiveFile, err := os.Open(result.ArtifactPath)
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	defer archiveFile.Close()
	reader := tar.NewReader(archiveFile)
	entries := map[string]bool{}
	for {
		header, err := reader.Next()
		if err != nil {
			break
		}
		entries[header.Name] = true
	}
	if !entries["site/index.html"] {
		t.Fatalf("expected site/index.html in archive, got %#v", entries)
	}
	if entries["site/app.log"] || entries["site/node_modules/pkg.json"] {
		t.Fatalf("unexpected excluded entries: %#v", entries)
	}
	if err := os.RemoveAll(sourceDir); err != nil {
		t.Fatalf("RemoveAll returned error: %v", err)
	}
	if err := runner.Restore(context.Background(), TaskSpec{Name: "site files", Type: "file", SourcePath: sourceDir}, result.ArtifactPath, writer); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(sourceDir, "index.html"))
	if err != nil {
		t.Fatalf("ReadFile returned error: %v", err)
	}
	if string(content) != "ok" {
		t.Fatalf("unexpected restored content: %s", string(content))
	}
}

func TestDirectoryExcludePatterns(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	for _, name := range []string{"temp/a", "work/cache-old/b", "public/temp/c", "cache-note", "log/d"} {
		diffWrite(t, filepath.Join(src, name), "data")
	}
	task := TaskSpec{
		ID: 1, Type: "file", SourcePath: src, TempDir: t.TempDir(), Compression: "none",
		ExcludePatterns: []string{"site/temp/", "cache-*/", "log/"},
	}
	check := func(mode string, manifest Manifest) {
		t.Helper()
		entries := manifest.index()
		for _, name := range []string{"site/temp", "site/temp/a", "site/work/cache-old", "site/work/cache-old/b", "site/log/d"} {
			if _, ok := entries[name]; ok {
				t.Errorf("%s: unexpected excluded entry %q", mode, name)
			}
		}
		for _, name := range []string{"site/public/temp/c", "site/cache-note"} {
			if _, ok := entries[name]; !ok {
				t.Errorf("%s: missing entry %q", mode, name)
			}
		}
	}

	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	check("full", *full.Manifest)

	plan, err := NewRepositoryStore(nil).BuildPlan(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Close(); err != nil {
		t.Fatal(err)
	}
	check("repository", plan.Manifest)

	diffWrite(t, filepath.Join(src, "work", "cache-new", "e"), "new")
	task.Differential, task.BaseManifest = true, *full.Manifest
	delta, err := runner.Run(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if delta.ManifestDelta == nil || len(delta.ManifestDelta.Changed) != 0 || len(delta.ManifestDelta.Deleted) != 0 {
		t.Fatalf("excluded directory changed the delta: %+v", delta.ManifestDelta)
	}
}

func TestFileRunnerRefreshesBaselineWithExcludedDirectory(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "cache-old", "item"), "cached")
	diffWrite(t, filepath.Join(src, "keep"), "keep")
	task := TaskSpec{SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	base, err := runner.Run(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}

	// 旧版全量包含现在应跳过的目录，合并恢复时不能把这些内容当作已删除。
	task.Differential, task.BaseManifest = true, *base.Manifest
	task.ExcludePatterns = []string{"cache-*/"}
	result, err := runner.Run(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Manifest == nil || result.ManifestDelta != nil {
		t.Fatal("expected a fresh full backup instead of a deletion delta")
	}
	names := diffArchiveNames(t, result.ArtifactPath)
	if !names["site/keep"] || names["site/cache-old/item"] || names[deletionsEntryName] {
		t.Fatalf("unexpected new baseline: %v", names)
	}
}

func observedPermissions(t *testing.T, name string) os.FileMode {
	t.Helper()
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestFileRunnerKeepsEmptySourceDirectory(t *testing.T) {
	src := filepath.Join(t.TempDir(), "empty")
	if err := os.Mkdir(src, 0o700); err != nil {
		t.Fatal(err)
	}
	mode := observedPermissions(t, src)
	runner := NewFileRunner()
	spec := TaskSpec{Type: "file", Name: "empty", SourcePath: src, TempDir: t.TempDir()}
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if entries := full.Manifest.index(); len(entries) != 1 || !entries["empty"].IsDir || entries["empty"].Mode != uint32(mode) {
		t.Fatalf("empty directory not recorded: %+v", entries)
	}
	dst := filepath.Join(t.TempDir(), "restore")
	restore := TaskSpec{RestoreTargetPath: dst, NewDirectoryOnly: true, SelectedPaths: []string{"empty"}}
	if err := runner.Restore(t.Context(), restore, full.ArtifactPath, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(dst, "empty")); err != nil || !info.IsDir() || info.Mode().Perm() != mode {
		t.Fatalf("restored directory: %v %v", info, err)
	}
}
