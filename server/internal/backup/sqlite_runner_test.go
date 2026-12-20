package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
)

func sqliteFixture(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqlite.DriverName, path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func execSQLite(t *testing.T, db *sql.DB, statement string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), statement); err != nil {
		t.Fatal(err)
	}
}

func expectSQLiteRow(t *testing.T, path string, want string) {
	t.Helper()
	db := sqliteFixture(t, path)
	var got string
	if err := db.QueryRowContext(t.Context(), "SELECT value FROM entries WHERE rowid=42").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSQLiteRunnerRunAndRestore(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "data.db")
	db := sqliteFixture(t, dbPath)
	execSQLite(t, db, "CREATE TABLE entries(value TEXT); INSERT INTO entries(rowid,value) VALUES(42,'sqlite-data')")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	runner := NewSQLiteRunner()
	task := TaskSpec{Name: "sqlite backup", Type: "sqlite", TempDir: tempDir, Database: DatabaseSpec{Path: dbPath}}
	result, err := runner.Run(context.Background(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	current := sqliteFixture(t, dbPath)
	execSQLite(t, current, "UPDATE entries SET value='mutated'")
	if err := current.Close(); err != nil {
		t.Fatal(err)
	}
	if err := runner.Restore(context.Background(), task, result.ArtifactPath, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	expectSQLiteRow(t, dbPath, "sqlite-data")
}

func TestSQLiteRunnerIncludesCommittedWALOnly(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "账本 #1.db")
	db := sqliteFixture(t, source)
	execSQLite(t, db, "PRAGMA journal_mode=WAL")
	execSQLite(t, db, "PRAGMA wal_autocheckpoint=0")
	execSQLite(t, db, "CREATE TABLE entries(value TEXT); INSERT INTO entries(rowid,value) VALUES (42,'initial')")
	execSQLite(t, db, "PRAGMA wal_checkpoint(TRUNCATE)")
	execSQLite(t, db, "UPDATE entries SET value='committed'")
	if info, err := os.Stat(source + "-wal"); err != nil || info.Size() <= 32 {
		t.Fatalf("expected nonempty WAL: %v", err)
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(t.Context(), "UPDATE entries SET value='uncommitted'"); err != nil {
		t.Fatal(err)
	}
	task := TaskSpec{Name: "WAL", Type: "sqlite", TempDir: dir, Database: DatabaseSpec{Path: source}}
	snapshot, runErr := NewSQLiteRunner().Run(t.Context(), task, NopLogWriter{})
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
	expectSQLiteRow(t, snapshot.ArtifactPath, "committed")
	expectSQLiteRow(t, source, "committed")
}

func TestSQLiteRunnerRestoreValidatesBeforeReplacingAndHandlesWAL(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "destination.db")
	db := sqliteFixture(t, dbPath)
	execSQLite(t, db, "PRAGMA journal_mode=WAL")
	execSQLite(t, db, "CREATE TABLE entries(value TEXT); INSERT INTO entries(rowid,value) VALUES(42,'current')")
	task := TaskSpec{Name: "test", Type: "sqlite", TempDir: dir, Database: DatabaseSpec{Path: dbPath}}
	runner := NewSQLiteRunner()
	prior, err := runner.Run(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	execSQLite(t, db, "UPDATE entries SET value='recent'")
	truncated := filepath.Join(dir, "truncated.db")
	data, err := os.ReadFile(prior.ArtifactPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(truncated, data[:len(data)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runner.Restore(t.Context(), task, truncated, NopLogWriter{}); err == nil {
		t.Fatal("accepted truncated SQLite")
	}
	expectSQLiteRow(t, dbPath, "recent")
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(t.Context(), "UPDATE entries SET value='locked'"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	restoreErr := runner.Restore(ctx, task, prior.ArtifactPath, NopLogWriter{})
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(restoreErr, context.DeadlineExceeded) {
		t.Fatalf("locked restore: %v", restoreErr)
	}
	expectSQLiteRow(t, dbPath, "recent")
	if err := runner.Restore(t.Context(), task, prior.ArtifactPath, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	expectSQLiteRow(t, dbPath, "current")
	task.Database.Path = filepath.Join(dir, "new", "restored.db")
	if err := runner.Restore(t.Context(), task, prior.ArtifactPath, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
	expectSQLiteRow(t, task.Database.Path, "current")
	task.Database.Path = filepath.Join(dir, "orphan.db")
	if err := os.WriteFile(task.Database.Path+"-wal", []byte("orphan"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runner.Restore(t.Context(), task, prior.ArtifactPath, NopLogWriter{}); err == nil {
		t.Fatal("overwrote orphan WAL")
	}
	if _, err := os.Stat(task.Database.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected destination: %v", err)
	}
	if files, err := filepath.Glob(filepath.Join(dir, ".backupx-sqlite-*")); err != nil || len(files) != 0 {
		t.Fatalf("temporary files: %v %v", files, err)
	}
}

func TestValidateNewSQLitePathRejectsOrphanFilesBeforeRestore(t *testing.T) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		dir := t.TempDir()
		original := filepath.Join(dir, "ledger.db")
		destination := filepath.Join(dir, "recovered.db")
		if err := ValidateNewSQLitePath(original, destination); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(destination+suffix, []byte("existing"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ValidateNewSQLitePath(original, destination); err == nil {
			t.Errorf("accepted occupied destination with suffix %q", suffix)
		}
		if data, err := os.ReadFile(destination + suffix); err != nil || string(data) != "existing" {
			t.Errorf("changed destination %q: %q %v", suffix, data, err)
		}
	}
}

func TestSQLiteRestoreDoesNotClaimAnotherDatabaseJournal(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "inventory.db")
	execSQLite(t, sqliteFixture(t, other), "CREATE TABLE inventory(id INTEGER)")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := ValidateNewSQLitePath(filepath.Join(dir, "ledger.db"), other+suffix); err == nil {
			t.Fatalf("accepted companion filename %s", suffix)
		}
	}
}

func TestSQLiteRunnerMultiStepAndCleanup(t *testing.T) {
	dir := t.TempDir()
	task := TaskSpec{Name: "snapshot", Type: "sqlite", TempDir: dir, Database: DatabaseSpec{Path: filepath.Join(dir, "ledger")}}
	runner := NewSQLiteRunner()
	db := sqliteFixture(t, task.Database.Path)
	execSQLite(t, db, "PRAGMA page_size=1024")
	execSQLite(t, db, "CREATE TABLE entries(value TEXT); INSERT INTO entries(rowid,value) VALUES (42,'row'); INSERT INTO entries(value) VALUES(zeroblob(1048576))")
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runner.Run(stopped, task, NopLogWriter{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
	invalid := task
	invalid.Database.Path = filepath.Join(dir, "not-a-database")
	if err := os.WriteFile(invalid.Database.Path, []byte("invalid content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(t.Context(), invalid, NopLogWriter{}); err == nil {
		t.Fatal("invalid database accepted")
	}
	if files, err := filepath.Glob(filepath.Join(dir, "backupx-run-*")); err != nil || len(files) > 0 {
		t.Fatalf("unexpected temporary directories: %v %v", files, err)
	}
	snapshot, err := runner.Run(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(snapshot.ArtifactPath) != ".sqlite" {
		t.Fatal("no default extension")
	}
	if _, err := VerifySQLiteIntegrity(t.Context(), snapshot.ArtifactPath); err != nil {
		t.Fatal(err)
	}
	copyDB := sqliteFixture(t, snapshot.ArtifactPath)
	var size int
	if err := copyDB.QueryRowContext(t.Context(), "SELECT length(value) FROM entries WHERE rowid=43").Scan(&size); err != nil || size != 1048576 {
		t.Fatalf("last row size=%d: %v", size, err)
	}
}

func TestSQLiteParallelRestoreUsesExclusiveDestination(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "original.db")
	destination := filepath.Join(dir, "copies", "数据 #1.db")
	db := sqliteFixture(t, original)
	execSQLite(t, db, "CREATE TABLE entries(value TEXT); INSERT INTO entries(rowid,value) VALUES (42,'snapshot')")
	task := TaskSpec{Name: "parallel", TempDir: dir, Database: DatabaseSpec{Path: original}, RestoreTargetPath: destination}
	runner := NewSQLiteRunner()
	artifact, err := runner.Run(t.Context(), task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	execSQLite(t, db, "UPDATE entries SET value='live'")
	for _, invalid := range []string{dir, "relative.db", dir + "/copies/../new.db", original, original + "-wal"} {
		if err := ValidateNewSQLitePath(original, invalid); err == nil {
			t.Fatalf("accepted invalid SQLite path %q", invalid)
		}
	}
	if err := ValidateNewSQLitePath(original, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Dir(destination)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preflight modified filesystem: %v", err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- runner.Restore(t.Context(), task, artifact.ArtifactPath, NopLogWriter{}) }()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatalf("expected exactly one restore, got %v and %v", first, second)
	}
	expectSQLiteRow(t, destination, "snapshot")
	expectSQLiteRow(t, original, "live")
	if files, err := filepath.Glob(filepath.Join(filepath.Dir(destination), ".backupx-sqlite-*")); err != nil || len(files) > 0 {
		t.Fatalf("temporary copies: %v, %v", files, err)
	}
}
