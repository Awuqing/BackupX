package backup

import (
	"os"
	"path/filepath"
	"testing"
)

// 全量与差异之间发生类型变化（目录↔文件）时，合并到已有目录的恢复链应当成功。
// 新目录模式作为对照：同一恢复链在独占新目录中已能正确落地。
func TestRestoreDifferentialTypeChangeMergeMode(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "x", "child"), "old child")
	diffWrite(t, filepath.Join(src, "y"), "old file")
	spec := TaskSpec{Name: "web", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src, "x")); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(src, "x"), "new file")
	if err := os.Remove(filepath.Join(src, "y")); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(src, "y", "child"), "new child")
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{full.ArtifactPath, diff.ArtifactPath}

	freshDst := filepath.Join(t.TempDir(), "fresh")
	fresh := TaskSpec{NewDirectoryOnly: true, RestoreTargetPath: freshDst}
	if err := runner.RestoreFiles(t.Context(), fresh, paths, NopLogWriter{}); err != nil {
		t.Fatalf("fresh restore: %v", err)
	}
	diffAssertContent(t, filepath.Join(freshDst, "site", "x"), "new file")
	diffAssertContent(t, filepath.Join(freshDst, "site", "y", "child"), "new child")

	mergeDst := t.TempDir()
	merge := TaskSpec{RestoreTargetPath: mergeDst}
	if err := runner.RestoreFiles(t.Context(), merge, paths, NopLogWriter{}); err != nil {
		t.Fatalf("merge restore failed on type change: %v", err)
	}
	diffAssertContent(t, filepath.Join(mergeDst, "site", "x"), "new file")
	diffAssertContent(t, filepath.Join(mergeDst, "site", "y", "child"), "new child")
}

// 类型变化不得静默删除用户额外文件：目标目录含归档之外的内容时应报错并原样保留。
func TestRestoreTypeChangeKeepsNonEmptyUserDirectory(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "x", "child"), "old child")
	spec := TaskSpec{Name: "web", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src, "x")); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(src, "x"), "new file")
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	diffWrite(t, filepath.Join(mergeDst, "site", "x", "user-data"), "precious")
	merge := TaskSpec{RestoreTargetPath: mergeDst}
	if err := runner.RestoreFiles(t.Context(), merge, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{}); err == nil {
		t.Fatal("expected refusal to replace a directory holding unrelated user files")
	}
	diffAssertContent(t, filepath.Join(mergeDst, "site", "x", "user-data"), "precious")
}

// 选择性恢复叠加类型变化：仅选中范围落地，未选中的既有文件不受影响。
func TestRestoreTypeChangeSelectiveMerge(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "x", "child"), "old child")
	diffWrite(t, filepath.Join(src, "keep"), "keep")
	spec := TaskSpec{Name: "web", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src, "x")); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(src, "x"), "new file")
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	diffWrite(t, filepath.Join(mergeDst, "site", "unselected"), "stay")
	merge := TaskSpec{RestoreTargetPath: mergeDst, SelectedPaths: []string{"site/x"}}
	if err := runner.RestoreFiles(t.Context(), merge, []string{full.ArtifactPath, diff.ArtifactPath}, NopLogWriter{}); err != nil {
		t.Fatalf("selective merge restore: %v", err)
	}
	diffAssertContent(t, filepath.Join(mergeDst, "site", "x"), "new file")
	diffAssertContent(t, filepath.Join(mergeDst, "site", "unselected"), "stay")
	diffAssertAbsent(t, filepath.Join(mergeDst, "site", "keep"))
}

// 多份差异链中的类型变化：目录→文件→目录，合并恢复应得到最终形态。
func TestRestoreTypeChangeAcrossDifferentialChain(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "x", "child"), "gen1")
	spec := TaskSpec{Name: "web", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(src, "x")); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(src, "x"), "gen2 file")
	spec.BaseManifest, spec.Differential = *full.Manifest, true
	diff1, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(src, "x")); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(src, "x", "child2"), "gen3")
	diff2, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	merge := TaskSpec{RestoreTargetPath: mergeDst}
	paths := []string{full.ArtifactPath, diff1.ArtifactPath, diff2.ArtifactPath}
	if err := runner.RestoreFiles(t.Context(), merge, paths, NopLogWriter{}); err != nil {
		t.Fatalf("chain merge restore: %v", err)
	}
	diffAssertContent(t, filepath.Join(mergeDst, "site", "x", "child2"), "gen3")
	diffAssertAbsent(t, filepath.Join(mergeDst, "site", "x", "child"))
}
