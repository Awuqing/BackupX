package backup

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRestoreRejectsCorruptDeletionRecordsBeforeRemoval(t *testing.T) {
	runner := NewFileRunner()
	ctx := t.Context()
	base := writeTestTar(t, map[string][]byte{"kept": []byte("existing")})
	for _, tc := range []struct {
		name, data string
		cut        int64
	}{
		{"header", "[]", 7},
		{"payload", "[\"kept\"]", 515},
		{"json", "[\"kept\"", 0},
		{"unsafe path", "[\"../outside\"]", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := writeTestTar(t, map[string][]byte{deletionsEntryName: []byte(tc.data)})
			if tc.cut != 0 {
				if err := os.Truncate(bad, tc.cut); err != nil {
					t.Fatal(err)
				}
			}
			root := t.TempDir()
			diffWrite(t, filepath.Join(root, "outside"), "untouched")
			for _, fresh := range []bool{false, true} {
				target := filepath.Join(root, "target")
				if fresh {
					target = filepath.Join(root, "new")
				}
				task := TaskSpec{RestoreTargetPath: target, NewDirectoryOnly: fresh}
				if err := runner.RestoreFiles(ctx, task, []string{base, bad}, NopLogWriter{}); err == nil {
					t.Fatalf("invalid deletion list accepted, fresh=%v", fresh)
				}
				diffAssertContent(t, filepath.Join(root, "outside"), "untouched")
				if !fresh {
					diffAssertContent(t, filepath.Join(target, "kept"), "existing")
				}
			}
		})
	}
	noDeletes := writeTestTar(t, map[string][]byte{"new": []byte("next")})
	target := t.TempDir()
	if err := runner.RestoreFiles(ctx, TaskSpec{RestoreTargetPath: target}, []string{base, noDeletes}, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	diffAssertContent(t, filepath.Join(target, "kept"), "existing")
	diffAssertContent(t, filepath.Join(target, "new"), "next")
	f, err := os.Open(noDeletes)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := (&tarRestore{}).extract(ctx, f, true, NopLogWriter{}); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed archive: %v", err)
	}
}

func TestFileRestoreRejectsInvalidAndUnavailableTargets(t *testing.T) {
	runner := NewFileRunner()
	ctx := t.Context()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	dir := t.TempDir()
	target := filepath.Join(dir, "absent")
	task := TaskSpec{RestoreTargetPath: target}
	tarPath := writeTestTar(t, map[string][]byte{"file": []byte("value")})
	if err := runner.RestoreFiles(ctx, task, nil, NopLogWriter{}); err == nil {
		t.Fatal("empty restore chain succeeded")
	}
	if err := runner.Restore(cancelled, task, tarPath, NopLogWriter{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
	if err := runner.Restore(ctx, task, filepath.Join(dir, "missing.tar"), NopLogWriter{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing artifact: %v", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("target created before opening archive: %v", err)
	}
	blocked := filepath.Join(dir, "blocked")
	diffWrite(t, blocked, "existing")
	volume := filepath.VolumeName(dir) + string(filepath.Separator)
	for _, path := range []string{"relative", volume, blocked} {
		if err := ValidateNewRestoreDirectory(path); err == nil {
			t.Fatalf("preflight accepted %q", path)
		}
	}
	// Windows 可能将普通文件下的路径报告为不存在。实际创建时仍须拒绝该路径。
	for _, path := range []string{"relative", volume, blocked, filepath.Join(blocked, "new")} {
		if root, err := openFileRestoreRoot(TaskSpec{RestoreTargetPath: path, NewDirectoryOnly: true}); err == nil {
			root.Close()
			t.Fatalf("exclusive create accepted %q", path)
		}
	}
	if root, err := openRestoreRoot("relative", true); err == nil {
		root.Close()
		t.Fatal("created a relative root")
	}
	if err := runner.Restore(ctx, TaskSpec{}, tarPath, NopLogWriter{}); err == nil {
		t.Fatal("missing both target and source")
	}
	diffAssertContent(t, blocked, "existing")
	for _, size := range []limitedArchiveWriter{0, 512} {
		dst := size
		tw := tar.NewWriter(&dst)
		if err := writeDeletionsEntry(tw, []string{"file"}); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("deletion list limit %d: %v", size, err)
		}
	}
}

func TestRestoreSelectionAndMetadataInterruptions(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx := t.Context()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	diffWrite(t, filepath.Join(dir, "keep"), "original")
	if err := applyDeletions(cancelled, root, []string{"keep"}, NopLogWriter{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("deletion cancellation: %v", err)
	}
	if err := verifyRestoredSelection(cancelled, root, []string{"keep"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("verification cancellation: %v", err)
	}
	if err := verifyRestoredSelection(ctx, root, []string{"../other"}); err == nil {
		t.Fatal("accepted a non-local selection")
	}
	if err := restoreDirectoryMetadata(cancelled, root, []directoryMetadata{{path: "keep", mode: 0600}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("metadata cancellation: %v", err)
	}
	for _, mod := range []time.Time{{}, time.Now()} {
		if err := restoreDirectoryMetadata(ctx, root, []directoryMetadata{{path: "missing", modified: mod, mode: 0700}}); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("metadata of missing directory: %v", err)
		}
	}
	err = restoreRegularFile(cancelled, root, "keep", 0o600, time.Time{}, func(w io.Writer) error {
		_, err := io.WriteString(w, "replacement")
		return err
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled replacement: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "keep" {
		t.Fatalf("unexpected entries after cancellation: %v, %v", entries, err)
	}
	diffAssertContent(t, filepath.Join(dir, "keep"), "original")
}

func TestRestoreLegacyAndInvalidTarEntries(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name    string
		header  tar.Header
		success bool
	}{
		{"legacy link", tar.Header{Name: "legacy", Typeflag: tar.TypeSymlink}, true},
		{"invalid link", tar.Header{Name: "invalid", Typeflag: tar.TypeSymlink, Linkname: "../other"}, false},
		{"occupied link", tar.Header{Name: "preserved", Typeflag: tar.TypeSymlink, Linkname: "other"}, false},
		{"invalid name", tar.Header{Name: "../other", Typeflag: tar.TypeReg}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "restore")
			diffWrite(t, filepath.Join(dest, "preserved", "data"), "before")
			path := filepath.Join(dir, "archive.tar")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			tw := tar.NewWriter(f)
			if err := errors.Join(tw.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir}), tw.WriteHeader(&tc.header), tw.Close(), f.Close()); err != nil {
				t.Fatal(err)
			}
			var log capturingLogWriter
			err = NewFileRunner().Restore(ctx, TaskSpec{RestoreTargetPath: dest}, path, &log)
			if (err == nil) != tc.success {
				t.Fatalf("restore: %v", err)
			}
			if tc.success && !strings.Contains(strings.Join(log.lines, "\n"), "legacy") {
				t.Fatalf("missing warning for old link: %q", log)
			}
			diffAssertContent(t, filepath.Join(dest, "preserved", "data"), "before")
			if _, err := os.Lstat(filepath.Join(dest, "legacy")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("created an empty legacy link")
			}
		})
	}
}
