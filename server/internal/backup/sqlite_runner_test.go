package backup

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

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
