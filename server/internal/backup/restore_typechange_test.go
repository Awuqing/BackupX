package backup

import (
	"archive/tar"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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

// 写入失败时类型替换不得发生：原空目录保留，临时文件清理。
func TestRestoreTypeChangeWriteFailurePreservesDir(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "x", "child"), "old")
	spec := TaskSpec{Name: "web", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	// 手工构造差异归档：删除清单在前，文件条目声明 100 字节但只写 10 字节后截断。
	deltaPath := filepath.Join(t.TempDir(), "delta.tar")
	f, err := os.Create(deltaPath)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	payload, _ := json.Marshal([]string{"site/x/child"})
	if err := tw.WriteHeader(&tar.Header{Name: deletionsEntryName, Mode: 0o600, Size: int64(len(payload)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "site/x", Mode: 0o644, Size: 100, Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("0123456789")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	merge := TaskSpec{RestoreTargetPath: mergeDst}
	if err := runner.RestoreFiles(t.Context(), merge, []string{full.ArtifactPath, deltaPath}, NopLogWriter{}); err == nil {
		t.Fatal("expected truncated delta to fail")
	}
	info, err := os.Lstat(filepath.Join(mergeDst, "site", "x"))
	if err != nil || !info.IsDir() {
		t.Fatalf("original directory lost on write failure: %v %v", info, err)
	}
	entries, _ := os.ReadDir(filepath.Join(mergeDst, "site"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".backupx-") {
			t.Fatalf("temp leftover: %s", e.Name())
		}
	}
}

// 取消检查失败时类型替换不得发生：原空目录保留。
func TestRestoreTypeChangeCancelPreservesDir(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("x", 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	err = restoreRegularFile(ctx, root, "x", 0o600, time.Time{}, true, func(w io.Writer) error {
		cancel()
		_, wErr := w.Write([]byte("data"))
		return wErr
	})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	info, statErr := root.Lstat("x")
	if statErr != nil || !info.IsDir() {
		t.Fatalf("original directory lost on cancel: %v %v", info, statErr)
	}
}

// 全量恢复（无差异）保留原有拒绝语义：类型不符即报错，不替换。
func TestRestoreFullStillRejectsTypeMismatch(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "x"), "file content")
	spec := TaskSpec{Name: "web", Type: "file", SourcePath: src, TempDir: t.TempDir()}
	runner := NewFileRunner()
	full, err := runner.Run(t.Context(), spec, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	mergeDst := t.TempDir()
	diffWrite(t, filepath.Join(mergeDst, "site", "x", "user"), "keep")
	merge := TaskSpec{RestoreTargetPath: mergeDst}
	if err := runner.RestoreFiles(t.Context(), merge, []string{full.ArtifactPath}, NopLogWriter{}); err == nil {
		t.Fatal("full restore accepted type mismatch")
	}
	diffAssertContent(t, filepath.Join(mergeDst, "site", "x", "user"), "keep")
}

// swapDirForTemp 改名失败时按原状恢复目录。
func TestSwapDirForTempRestoresOnRenameFailure(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("x", 0o750); err != nil {
		t.Fatal(err)
	}
	st := dirState{mode: 0o750, modified: time.Now().Add(-time.Hour).Truncate(time.Second)}
	if err := swapDirForTemp(root, "x", "missing-tmp", st); err == nil {
		t.Fatal("expected rename failure")
	}
	info, err := root.Lstat("x")
	if err != nil || !info.IsDir() {
		t.Fatalf("directory not restored: %v %v", info, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o750 {
		t.Fatalf("directory mode not restored: %v", info.Mode())
	}
}

// CDC/全量调用方（allowTypeChange=false）对目录目标保留拒绝语义。
func TestRestoreRegularFileNoTypeChangeRejectsDir(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("x", 0o755); err != nil {
		t.Fatal(err)
	}
	err = restoreRegularFile(t.Context(), root, "x", 0o600, time.Time{}, false, func(w io.Writer) error {
		_, wErr := w.Write([]byte("data"))
		return wErr
	})
	if err == nil {
		t.Fatal("accepted directory target without type-change permission")
	}
	info, statErr := root.Lstat("x")
	if statErr != nil || !info.IsDir() {
		t.Fatalf("directory touched: %v %v", info, statErr)
	}
}
