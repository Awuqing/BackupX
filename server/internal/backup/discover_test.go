package backup

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type discoveryExecutor struct {
	fail   bool
	output string
	env    []string
}

func (e *discoveryExecutor) LookPath(name string) (string, error) { return name, nil }
func (e *discoveryExecutor) Run(_ context.Context, _ string, _ []string, opts CommandOptions) error {
	e.env = opts.Env
	if e.fail {
		if _, err := io.WriteString(opts.Stderr, "private-fixture in stderr"); err != nil {
			return err
		}
		return errors.New("private-fixture in error")
	}
	_, err := io.WriteString(opts.Stdout, e.output)
	return err
}

func TestDiscoverDatabasesHidesClientDiagnostics(t *testing.T) {
	for kind, env := range map[string]string{"mysql": "MYSQL_PWD", "postgresql": "PGPASSWORD"} {
		req := DiscoverRequest{Type: kind, Password: " private-fixture "}
		executor := &discoveryExecutor{fail: true}
		if _, err := DiscoverDatabases(t.Context(), executor, req); err == nil || strings.Contains(err.Error(), "private-fixture") {
			t.Errorf("%s: unexpected error details", kind)
		}
		if len(executor.env) != 1 || executor.env[0] != env+"="+req.Password {
			t.Fatal("database password changed")
		}
		executor.fail = false
		if names, err := DiscoverDatabases(t.Context(), executor, req); err != nil || names == nil || len(names) > 0 {
			t.Errorf("%s: want empty list", kind)
		}
		executor.output = "orders\n报表\n"
		if names, err := DiscoverDatabases(t.Context(), executor, req); err != nil || strings.Join(names, ",") != "orders,报表" {
			t.Errorf("%s: database names changed", kind)
		}
	}
}
