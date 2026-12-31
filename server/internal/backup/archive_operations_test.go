package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type archiveMessages []string

func (m *archiveMessages) WriteLine(line string) { *m = append(*m, line) }

func TestTarGzFiltersAndRestoresNestedFiles(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	src := filepath.Join(dir, "site")
	for _, name := range []string{"main", "docs/说明.txt", "tmp/debug.log", "cache/x", "cache/deep/y", "old/scratch-part"} {
		diffWrite(t, filepath.Join(src, name), name)
	}
	var log archiveMessages
	archive := filepath.Join(dir, "export", "site.tar.gz")
	size, err := CreateTarGz(ctx, src, []string{" ", "site/cache", " *.log ", "scratch"}, archive, &log)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(archive)
	if err != nil || size <= 0 || info.Size() != size {
		t.Fatalf("archive size %d, stat %v, err %v", size, info, err)
	}
	if len(log) != 2 || !strings.Contains(strings.Join(log, "\n"), "debug.log") {
		t.Fatalf("excluded file log: %v", log)
	}
	dst := filepath.Join(dir, "restore")
	log = nil
	if err := ExtractTarGz(ctx, archive, dst, &log); err != nil {
		t.Fatal(err)
	}
	if len(log) != 2 {
		t.Fatalf("restored file log: %v", log)
	}
	for _, name := range []string{"main", "docs/说明.txt"} {
		diffAssertContent(t, filepath.Join(dst, "site", name), name)
	}
	for _, name := range []string{"tmp/debug.log", "cache", "old/scratch-part"} {
		if _, err := os.Stat(filepath.Join(dst, "site", name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("unexpected path %q: %v", name, err)
		}
	}
}

func TestTarGzCancellationAndUnusablePaths(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	src := filepath.Join(dir, "file.txt")
	diffWrite(t, src, "payload")
	archive := filepath.Join(dir, "backup.tar.gz")
	if _, err := CreateTarGz(ctx, src, nil, archive, nil); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := CreateTarGz(cancelled, src, nil, filepath.Join(dir, "cancel.gz"), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel creation: %v", err)
	}
	if err := ExtractTarGz(cancelled, archive, filepath.Join(dir, "cancel"), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel extraction: %v", err)
	}
	missing := filepath.Join(dir, "absent")
	for _, tc := range []struct{ source, target string }{
		{missing, filepath.Join(dir, "empty.gz")},
		{src, dir},
		{src, filepath.Join(src, "output.gz")},
	} {
		if _, err := CreateTarGz(ctx, tc.source, nil, tc.target, nil); err == nil {
			t.Errorf("created %q from %q", tc.target, tc.source)
		}
	}
	dst := filepath.Join(dir, "out")
	if err := os.MkdirAll(filepath.Join(dst, "file.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ source, target string }{
		{archive, dst}, {archive, src}, {missing, dst}, {src, dst},
	} {
		if err := ExtractTarGz(ctx, tc.source, tc.target, nil); err == nil {
			t.Errorf("extracted %q to %q", tc.source, tc.target)
		}
	}
	diffAssertContent(t, src, "payload")
}

func TestTarGzRejectsIncompleteEntries(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"header", "read tar entry"}, {"payload", "write restore file"}, {"directory", "create restore directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var raw bytes.Buffer
			tw := tar.NewWriter(&raw)
			header := &tar.Header{Name: "entry", Typeflag: tar.TypeReg, Size: 12, Mode: 0o644}
			dst := filepath.Join(dir, "dst")
			if tc.name == "directory" {
				header.Typeflag, header.Size = tar.TypeDir, 0
				diffWrite(t, filepath.Join(dst, "entry"), "keep")
			}
			if err := tw.WriteHeader(header); err != nil {
				t.Fatal(err)
			}
			if tc.name == "header" {
				raw.Truncate(20)
			}
			var compressed bytes.Buffer
			gz := gzip.NewWriter(&compressed)
			if _, err := gz.Write(raw.Bytes()); err != nil {
				t.Fatal(err)
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "partial.tar.gz")
			if err := os.WriteFile(file, compressed.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := ExtractTarGz(t.Context(), file, dst, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
			if tc.name == "directory" {
				diffAssertContent(t, filepath.Join(dst, "entry"), "keep")
			}
		})
	}
}

func TestBackupRegistryNormalizesAliasesAndReturnsIndependentLists(t *testing.T) {
	var registry Registry
	registry.Register(nil)
	registry.Register(NewPostgreSQLRunner(nil))
	registry.Register(NewFileRunner())
	got := registry.Types()
	if !slices.Equal(got, []string{"file", "postgresql"}) {
		t.Fatalf("unexpected runner types: %v", got)
	}
	got[0] = "changed"
	if registry.Types()[0] != "file" {
		t.Fatal("caller changed registry")
	}
	if runner, err := registry.Runner(" PGSQL "); err != nil || runner.Type() != "postgresql" {
		t.Fatalf("alias lookup: %v, %v", runner, err)
	}
	if _, err := registry.Runner("invalid"); err == nil {
		t.Fatal("unexpected runner")
	}
}

func TestCommandExecutorRejectsMissingProgramAndCancelledWork(t *testing.T) {
	exec := NewOSCommandExecutor()
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := exec.LookPath(missing); err == nil {
		t.Fatal("accepted a missing program")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = exec.Run(ctx, self, []string{"-test.run=^$"}, CommandOptions{Env: []string{"BACKUPX_TEST_CANCELLED=1"}, Stdout: &out})
	if !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatalf("cancelled execution produced %q, err %v", out.String(), err)
	}
}
