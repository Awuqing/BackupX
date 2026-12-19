package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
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
