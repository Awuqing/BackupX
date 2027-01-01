package backup

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSQLiteRejectsUnavailableSourcesAndRestoreTargets(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	valid := filepath.Join(dir, "source.db")
	db := sqliteFixture(t, valid)
	execSQLite(t, db, "CREATE TABLE entries(value TEXT); INSERT INTO entries(rowid,value) VALUES(42,'original')")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	r := NewSQLiteRunner()
	empty, missing := filepath.Join(dir, "empty"), filepath.Join(dir, "missing")
	diffWrite(t, empty, "")
	for _, path := range []string{"", dir, empty, missing} {
		task := TaskSpec{TempDir: dir, Database: DatabaseSpec{Path: path}}
		if result, err := r.Run(ctx, task, NopLogWriter{}); err == nil || result != nil {
			t.Fatalf("accepted source %q: %v", path, result)
		}
	}
	task := TaskSpec{TempDir: empty, Database: DatabaseSpec{Path: valid}}
	if result, err := r.Run(ctx, task, NopLogWriter{}); err == nil || result != nil {
		t.Fatalf("temporary directory was a file: %v %v", result, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := r.Restore(cancelled, task, valid, NopLogWriter{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled restore: %v", err)
	}
	for _, tc := range []struct{ original, alternate, artifact string }{
		{"", "", valid},
		{valid, valid + "-wal", valid},
		{valid, "", missing},
		{valid, "", dir},
		{valid, "", empty},
		{valid, "", valid},
		{filepath.Join(empty, "other.db"), "", valid},
		{valid, filepath.Join(empty, "other.db"), valid},
	} {
		task := TaskSpec{Database: DatabaseSpec{Path: tc.original}, RestoreTargetPath: tc.alternate}
		if err := r.Restore(ctx, task, tc.artifact, NopLogWriter{}); err == nil {
			t.Fatalf("accepted invalid restore: %+v", tc)
		}
	}
	for _, source := range []string{missing, valid + "\x00suffix"} {
		if err := sqliteSnapshot(ctx, source, filepath.Join(dir, "copy.db")); err == nil || !strings.Contains(err.Error(), "source:") {
			t.Fatalf("missing source: %v", err)
		}
	}
	if err := sqliteSnapshot(ctx, valid, filepath.Join(missing, "copy.db")); err == nil || !strings.Contains(err.Error(), "destination:") {
		t.Fatalf("nonexistent destination parent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "copy.db")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial copy: %v", err)
	}
	expectSQLiteRow(t, valid, "original")
}

func TestDatabaseRunnerMissingClientAndLostDumpStream(t *testing.T) {
	ctx := t.Context()
	executor := &fakeCommandExecutor{}
	for _, runner := range []BackupRunner{NewMySQLRunner(executor), NewMongoDBRunner(executor), NewPostgreSQLRunner(executor)} {
		t.Run(runner.Type(), func(t *testing.T) {
			root := t.TempDir()
			task := TaskSpec{TempDir: root, Name: "sample", Database: DatabaseSpec{Names: []string{"app"}}}
			artifact := filepath.Join(t.TempDir(), "dump")
			diffWrite(t, artifact, "payload")
			executor.lookupErr = os.ErrNotExist
			executor.runFunc = func(string, []string, CommandOptions) error {
				t.Fatal("ran the client before validating input")
				return nil
			}
			if _, err := runner.Run(ctx, task, NopLogWriter{}); err == nil {
				t.Fatal("accepted missing dump client")
			}
			if err := runner.Restore(ctx, task, artifact, NopLogWriter{}); err == nil {
				t.Fatal("accepted missing restore client")
			}
			executor.lookupErr = nil
			missing := filepath.Join(root, "missing")
			// PostgreSQL 由 psql -f 读取文件，其他两个客户端从标准输入读取。
			executor.runFunc = func(name string, args []string, _ CommandOptions) error {
				if name != "psql" || len(args) < 2 || args[len(args)-2] != "-f" || args[len(args)-1] != missing {
					t.Fatalf("unexpected command for missing input: %s %q", name, args)
				}
				return os.ErrNotExist
			}
			if err := runner.Restore(ctx, task, missing, NopLogWriter{}); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing artifact: %v", err)
			}
			task.TempDir = artifact
			if _, err := runner.Run(ctx, task, NopLogWriter{}); err == nil {
				t.Fatal("accepted a file as temporary directory")
			}
			task.TempDir = root
			executor.runFunc = func(_ string, _ []string, options CommandOptions) error {
				return options.Stdout.(*os.File).Close()
			}
			if result, err := runner.Run(ctx, task, NopLogWriter{}); !errors.Is(err, os.ErrClosed) || result != nil {
				t.Fatalf("closed dump stream reported success: %+v, %v", result, err)
			}
			if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
				t.Fatalf("failed dump left files: %v, %v", files, err)
			}
		})
	}
}

func TestMySQLRestoreRoutesPlainSQLAndReportsImportFailure(t *testing.T) {
	executor := &fakeCommandExecutor{}
	r := NewMySQLRunner(executor)
	ctx := t.Context()
	dir := t.TempDir()
	artifact := filepath.Join(dir, "plain.sql")
	diffWrite(t, artifact, "SELECT 1;")
	task := TaskSpec{TempDir: dir, Database: DatabaseSpec{Names: []string{"sample"}}}
	if resolved, err := r.PrepareRestore(ctx, task, artifact, NopLogWriter{}); err != nil || resolved != artifact {
		t.Fatalf("unexpected plain SQL preparation: %q %v", resolved, err)
	}
	if _, err := r.PrepareRestore(ctx, task, filepath.Join(dir, "missing", "archive.pitr.tar"), NopLogWriter{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nonexistent PITR parent: %v", err)
	}
	executor.runFunc = func(name string, _ []string, opts CommandOptions) error {
		data, err := io.ReadAll(opts.Stdin)
		if err != nil || name != "mysql" || string(data) != "SELECT 1;" {
			t.Fatalf("unexpected import: %s, %q, %v", name, data, err)
		}
		_, _ = io.WriteString(opts.Stderr, "import failed")
		return io.ErrUnexpectedEOF
	}
	if err := r.Restore(ctx, task, artifact, NopLogWriter{}); !errors.Is(err, io.ErrUnexpectedEOF) || !strings.Contains(err.Error(), "import failed") {
		t.Fatalf("mysql error: %v", err)
	}
}

func TestArchiveChecksumIncludesTrailingPadding(t *testing.T) {
	path := writeTestTar(t, map[string][]byte{"item": []byte("payload")})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	previous := fmt.Sprintf("%x", sha256.Sum256(raw))
	raw = append(raw, make([]byte, 512)...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if report, err := VerifyTarArchive(path, previous); err == nil || report == nil || report.ChecksumOK {
		t.Fatalf("obsolete checksum accepted: %v, %v", report, err)
	}
	if report, err := VerifyTarArchive(path, fmt.Sprintf("%X", sha256.Sum256(raw))); err != nil || !report.ChecksumOK || report.FileBytes != 7 {
		t.Fatalf("padded archive: %v, %v", report, err)
	}
	if err := os.Truncate(path, 24); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyTarArchive(path, ""); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated header: %v", err)
	}
}

func TestStorageKeyFallbackUsesUTCRecordNamespace(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 1, 2, 0, time.FixedZone("UTC+8", 8*3600))
	if got := BuildStorageKey("  ", at, "data.tar"); got != "BackupX/file/251231/data.tar" {
		t.Fatal(got)
	}
	if got := BuildRecordStorageKey("", at, 42, "data.tar"); got != "BackupX/file/251231/records/42/data.tar" {
		t.Fatal(got)
	}
}
