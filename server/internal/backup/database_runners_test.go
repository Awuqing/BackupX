package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type fakeCommandExecutor struct {
	hanaHelp  *string
	lastName  string
	lastArgs  []string
	env       []string
	lookupErr error
	runFunc   func(name string, args []string, options CommandOptions) error
}

func (f *fakeCommandExecutor) LookPath(string) (string, error) {
	if f.lookupErr != nil {
		return "", f.lookupErr
	}
	return "/usr/bin/fake", nil
}

func (f *fakeCommandExecutor) Run(_ context.Context, name string, args []string, options CommandOptions) error {
	if name == "hdbsql" && len(args) == 1 && args[0] == "-h2" {
		help := "-stdin\n-optionsfile <file>\n"
		if f.hanaHelp != nil {
			help = *f.hanaHelp
		}
		_, err := io.WriteString(options.Stdout, help)
		return err
	}
	f.lastName = name
	f.lastArgs = append([]string{}, args...)
	f.env = append([]string{}, options.Env...)
	if f.runFunc != nil {
		return f.runFunc(name, args, options)
	}
	return nil
}

func TestFailedDatabaseDumpsRemovePartialFiles(t *testing.T) {
	executor := &fakeCommandExecutor{}
	for _, runner := range []BackupRunner{NewMySQLRunner(executor), NewMongoDBRunner(executor), NewPostgreSQLRunner(executor)} {
		t.Run(runner.Type(), func(t *testing.T) {
			dir := t.TempDir()
			task := TaskSpec{TempDir: dir, Name: "site", Database: DatabaseSpec{Names: []string{"app"}}}
			for _, partial := range []bool{true, false} {
				executor.runFunc = func(_ string, _ []string, options CommandOptions) error {
					file := options.Stdout.(*os.File)
					if filepath.Dir(filepath.Dir(file.Name())) != dir {
						t.Fatalf("dump ignored configured directory: %s", file.Name())
					}
					if partial {
						if _, err := file.WriteString("incomplete dump"); err != nil {
							return err
						}
						return errors.New("connection lost")
					}
					return nil
				}
				if result, err := runner.Run(context.Background(), task, NopLogWriter{}); err == nil || result != nil {
					t.Fatal("unexpected successful empty or partial dump")
				}
				if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
					t.Fatalf("failed dump leaked temporary files: %v, %v", entries, err)
				}
			}
		})
	}
}

func TestMySQLRunnerUsesExpectedCommands(t *testing.T) {
	executor := &fakeCommandExecutor{runFunc: func(name string, args []string, options CommandOptions) error {
		if options.Stdout != nil {
			_, _ = io.WriteString(options.Stdout, "mysql dump")
		}
		return nil
	}}
	runner := NewMySQLRunner(executor)
	result, err := runner.Run(context.Background(), TaskSpec{Name: "mysql", Type: "mysql", Database: DatabaseSpec{Host: "127.0.0.1", Port: 3306, User: "root", Password: "secret", Names: []string{"app, audit"}}}, NopLogWriter{})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if executor.lastName != "mysqldump" {
		t.Fatalf("expected mysqldump, got %s", executor.lastName)
	}
	if len(executor.lastArgs) == 0 || executor.lastArgs[len(executor.lastArgs)-2] != "app" || executor.lastArgs[len(executor.lastArgs)-1] != "audit" {
		t.Fatalf("unexpected mysql args: %#v", executor.lastArgs)
	}
	if _, err := os.Stat(result.ArtifactPath); err != nil {
		t.Fatalf("artifact file missing: %v", err)
	}
}

func TestPostgreSQLRunnerRestoreUsesPsql(t *testing.T) {
	executor := &fakeCommandExecutor{}
	runner := NewPostgreSQLRunner(executor)
	artifact := filepathJoinTempFile(t, "restore.sql", "select 1;")
	if err := runner.Restore(context.Background(), TaskSpec{Name: "postgres", Type: "postgresql", Database: DatabaseSpec{Host: "127.0.0.1", Port: 5432, User: "postgres", Password: "secret"}}, artifact, NopLogWriter{}); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	if executor.lastName != "psql" {
		t.Fatalf("expected psql, got %s", executor.lastName)
	}
	args := executor.lastArgs
	i := argIndex(args, "-v")
	if i < 0 || i+1 >= len(args) || args[i+1] != "ON_ERROR_STOP=1" || argIndex(args, "-X") < 0 || argIndex(args, "-w") < 0 {
		t.Fatal("psql missing noninteractive failure handling")
	}
	fail := errors.New("script error")
	executor.runFunc = func(string, []string, CommandOptions) error { return fail }
	log := &capturingLogWriter{}
	if err := runner.Restore(t.Context(), TaskSpec{Type: "postgresql"}, artifact, log); !errors.Is(err, fail) {
		t.Errorf("psql failure lost: %v", err)
	}
	for _, line := range log.lines {
		if line == "PostgreSQL 恢复完成" {
			t.Fatal("reported failed script as successful")
		}
	}
}

func TestMySQLRunnerReturnsLookupError(t *testing.T) {
	runner := NewMySQLRunner(&fakeCommandExecutor{lookupErr: errors.New("missing")})
	_, err := runner.Run(context.Background(), TaskSpec{Name: "mysql", Type: "mysql", Database: DatabaseSpec{Host: "127.0.0.1", Port: 3306, User: "root", Password: "secret", Names: []string{"app"}}}, NopLogWriter{})
	if err == nil {
		t.Fatal("expected error when mysqldump is missing")
	}
}

func filepathJoinTempFile(t *testing.T, name string, content string) string {
	t.Helper()
	filePath := t.TempDir() + "/" + name
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	return filePath
}

func TestPostgreSQLRunnerRejectsEmptySecondDatabase(t *testing.T) {
	dir := t.TempDir()
	executor := &fakeCommandExecutor{runFunc: func(_ string, args []string, opts CommandOptions) error {
		if args[len(args)-1] == "app" {
			_, err := io.WriteString(opts.Stdout, "first dump")
			return err
		}
		return nil
	}}
	task := TaskSpec{Type: "postgresql", TempDir: dir, Database: DatabaseSpec{Names: []string{"app", "missing"}}}
	if result, err := NewPostgreSQLRunner(executor).Run(t.Context(), task, NopLogWriter{}); err == nil || result != nil {
		t.Fatal("empty database counted as complete")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("left partial dump on disk")
	}
}

func TestPostgreSQLRunnerRunAppendsMultipleDatabaseDumps(t *testing.T) {
	executor := &fakeCommandExecutor{runFunc: func(name string, args []string, options CommandOptions) error {
		_, _ = io.Copy(options.Stdout, bytes.NewBufferString(args[len(args)-1]))
		return nil
	}}
	runner := NewPostgreSQLRunner(executor)
	result, err := runner.Run(context.Background(), TaskSpec{Name: "pg", Type: "postgresql", Database: DatabaseSpec{Host: "127.0.0.1", Port: 5432, User: "postgres", Password: "secret", Names: []string{"app", "audit"}}}, NopLogWriter{})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	content, err := os.ReadFile(result.ArtifactPath)
	if err != nil {
		t.Fatalf("ReadFile returned error: %v", err)
	}
	if result.Size != int64(len(content)) || result.StorageKey == "" {
		t.Fatal("missing final artifact metadata")
	}
	if !bytes.Contains(content, []byte("app")) || !bytes.Contains(content, []byte("audit")) {
		t.Fatalf("unexpected pg dump content: %s", string(content))
	}
}
