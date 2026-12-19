package backup

import (
	"strings"
	"testing"
)

func TestDatabaseNamesCannotChangeClientConnectionOptions(t *testing.T) {
	executor := &fakeCommandExecutor{}
	for _, runner := range []BackupRunner{NewPostgreSQLRunner(executor), NewMySQLRunner(executor)} {
		if err := ValidateDatabaseScope(runner.Type(), "orders, sales records,财务"); err != nil {
			t.Fatal(err)
		}
		names := []string{"orders;other", "orders\nother"}
		if runner.Type() == "mysql" {
			names = append(names, "-option")
		} else {
			names = append(names, "example=value", "postgres://fixture.invalid", "postgresql://fixture.invalid")
		}
		for _, name := range names {
			task := TaskSpec{Type: runner.Type(), Database: DatabaseSpec{Names: []string{"app", name}}, TempDir: t.TempDir()}
			if _, err := runner.Run(t.Context(), task, NopLogWriter{}); err == nil || executor.lastName != "" {
				t.Errorf("unexpected %s input accepted", runner.Type())
			}
		}
	}
}

func TestSingleDatabaseScopeRefusesAmbiguousTasks(t *testing.T) {
	executor := &fakeCommandExecutor{}
	for _, runner := range []BackupRunner{NewMongoDBRunner(executor), NewSAPHANARunner(executor)} {
		for _, names := range [][]string{{"one,two"}, {"one", "two"}, {"one\ntwo"}, {"one;two"}, {""}, {","}, {"*"}, {"one,"}, {}} {
			task := TaskSpec{Type: runner.Type(), Database: DatabaseSpec{Names: names}, TempDir: t.TempDir()}
			if _, err := runner.Run(t.Context(), task, NopLogWriter{}); err == nil || !strings.Contains(err.Error(), "一个数据库") {
				t.Errorf("backup %s names=%q: %v", task.Type, names, err)
			}
			if err := runner.Restore(t.Context(), task, "unused", NopLogWriter{}); err == nil || !strings.Contains(err.Error(), "一个数据库") {
				t.Errorf("restore %s names=%q: %v", task.Type, names, err)
			}
		}
	}
	if executor.lastName != "" {
		t.Fatal("ambiguous scope invoked a client")
	}
}
