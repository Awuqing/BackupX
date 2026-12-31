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

func TestDatabaseArchiveNestedVolumeAndDestinationConflicts(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(t.TempDir(), "snapshot.tar")
	ctx := t.Context()
	if err := packageBackupFiles(ctx, filepath.Join(dir, "missing"), archive, NopLogWriter{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source: %v", err)
	}
	diffWrite(t, filepath.Join(dir, "part", "db"), "snapshot")
	if err := packageBackupFiles(ctx, dir, archive, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	diffWrite(t, filepath.Join(dir, "part", "db"), "changed")
	if err := packageBackupFiles(ctx, dir, archive, NopLogWriter{}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing archive: %v", err)
	}
	dest := t.TempDir()
	if err := extractTarArchive(ctx, archive, dest); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "part", "db")); err != nil || string(data) != "snapshot" {
		t.Fatalf("restored %q: %v", data, err)
	}
	if err := extractTarArchive(ctx, archive, filepath.Join(dest, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing target: %v", err)
	}
	conflict := t.TempDir()
	diffWrite(t, filepath.Join(conflict, "part"), "existing")
	if err := extractTarArchive(ctx, archive, conflict); err == nil {
		t.Fatal("accepted a file in place of a volume directory")
	}
	if data, err := os.ReadFile(filepath.Join(conflict, "part")); err != nil || string(data) != "existing" {
		t.Fatalf("conflicting file changed: %q, %v", data, err)
	}
}

func TestDatabaseArchiveInterruptions(t *testing.T) {
	source := fstest.MapFS{"dump": {Data: []byte("snapshot")}}
	// 模拟 tar 头写入时和数据体写入时空间不足。
	for _, size := range []limitedArchiveWriter{0, 512} {
		dst := size
		if n, err := writeDatabaseArchive(t.Context(), source, &dst); n != 0 || !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("limit %d: %d files, %v", size, n, err)
		}
	}
	archive := writeTestTar(t, map[string][]byte{"volume": []byte("snapshot")})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := walkDatabaseArchive(ctx, archive, func(_ string, _ int64, r io.Reader) error {
		cancel()
		if n, err := io.Copy(io.Discard, r); n != 0 || !errors.Is(err, context.Canceled) {
			t.Fatalf("read after cancellation: %d, %v", n, err)
		}
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := extractTarArchive(ctx, archive, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled extraction: %v", err)
	}
	if _, err := writeDatabaseArchive(ctx, source, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled write: %v", err)
	}
	for _, length := range []int64{515, 60} {
		if err := os.Truncate(archive, length); err != nil {
			t.Fatal(err)
		}
		if err := extractTarArchive(t.Context(), archive, t.TempDir()); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("truncated at %d: %v", length, err)
		}
	}
	if err := extractTarArchive(t.Context(), writeTestTar(t, nil), t.TempDir()); err == nil {
		t.Fatal("accepted an empty archive")
	}
}

func TestArtifactVerificationReportsMissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for name, verify := range map[string]func(string) (*VerifyReport, error){
		"tar":        func(path string) (*VerifyReport, error) { return VerifyTarArchive(path, "") },
		"sqlite":     VerifySQLiteFile,
		"mysql":      VerifyMySQLDump,
		"postgresql": VerifyPostgreSQLDump,
		"hana":       func(path string) (*VerifyReport, error) { return VerifySAPHANAArchive(t.Context(), path) },
	} {
		if _, err := verify(missing); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSQLiteChangedOrCanceledSourceLeavesNoDestination(t *testing.T) {
	source := filepath.Join(t.TempDir(), "backup.db")
	diffWrite(t, source, "original")
	old, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	root, err := os.OpenRoot(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	diffWrite(t, source, "longer snapshot")
	if err := restoreNewSQLite(t.Context(), source, old, root, "new.db"); err == nil {
		t.Fatal("accepted a source modified after validation")
	}
	current, err := os.Stat(source)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := restoreNewSQLite(ctx, source, current, root, "new.db"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled restore: %v", err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := restoreNewSQLite(t.Context(), source, current, root, "new.db"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed source: %v", err)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 0 {
		t.Fatalf("partial restore left behind: %v, %v", files, err)
	}
}
