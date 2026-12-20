package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"
)

type limitedArchiveWriter int

func (w *limitedArchiveWriter) Write(p []byte) (int, error) {
	if len(p) > int(*w) {
		return 0, io.ErrClosedPipe
	}
	*w -= limitedArchiveWriter(len(p))
	return len(p), nil
}

func TestDatabaseArchiveRejectsIncompleteOutputs(t *testing.T) {
	// 只允许写完一个条目和对齐填充，模拟写入 tar 结束块时磁盘已满。
	dst := limitedArchiveWriter(1024)
	source := fstest.MapFS{"dump": {Data: []byte("fixture")}}
	if _, err := writeDatabaseArchive(t.Context(), source, &dst); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("footer write: %v", err)
	}
	for _, file := range []*fstest.MapFile{{}, {Mode: os.ModeSymlink, Data: []byte("dump")}} {
		source["part"] = file
		if _, err := writeDatabaseArchive(t.Context(), source, io.Discard); err == nil {
			t.Fatal("accepted invalid part")
		}
	}
	dir := t.TempDir()
	artifact := filepath.Join(t.TempDir(), "archive.tar")
	if err := packageBackupFiles(t.Context(), dir, artifact, NopLogWriter{}); err == nil {
		t.Fatal("accepted empty directory")
	}
	if _, err := os.Stat(artifact); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial archive remains: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := packageBackupFiles(ctx, dir, artifact, NopLogWriter{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestDatabaseArchiveExtractionRequiresCompletePrivateFiles(t *testing.T) {
	for _, names := range [][]string{{"../data"}, {"data/../x"}, {"/absolute"}, {"a\\b"}, {"data", "data"}, {"bad-link"}} {
		buf := new(bytes.Buffer)
		w := tar.NewWriter(buf)
		for _, name := range names {
			h := &tar.Header{Name: name, Mode: 0644, Typeflag: tar.TypeReg, Size: 1}
			if name == "bad-link" {
				h.Typeflag = tar.TypeSymlink
				h.Linkname = "data"
				h.Size = 0
			}
			if err := w.WriteHeader(h); err != nil {
				t.Fatal(err)
			}
			if h.Size > 0 {
				if _, err := w.Write([]byte("x")); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		artifact := filepath.Join(t.TempDir(), "data.tar")
		if err := os.WriteFile(artifact, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if err := extractTarArchive(t.Context(), artifact, t.TempDir()); err == nil {
			t.Errorf("accepted %q", names)
		}
	}
	path := writeTestTar(t, map[string][]byte{"chan_0/data": []byte("abc")})
	dest := t.TempDir()
	if err := extractTarArchive(t.Context(), path, dest); err != nil {
		t.Fatal(err)
	}
	if err := extractTarArchive(t.Context(), path, dest); err == nil {
		t.Fatal("overwrote existing file")
	}
	stat, err := os.Stat(filepath.Join(dest, "chan_0", "data"))
	if err != nil || !stat.Mode().IsRegular() || stat.Size() != 3 || runtime.GOOS != "windows" && stat.Mode().Perm()&0077 != 0 {
		t.Fatalf("stat %v %v", stat, err)
	}
	if err := os.Truncate(path, 1024); err != nil {
		t.Fatal(err)
	}
	if err := extractTarArchive(t.Context(), path, t.TempDir()); err == nil {
		t.Fatal("accepted an archive without end markers")
	}
}
