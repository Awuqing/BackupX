package backup

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestMongoDBCredentialsArePrivateAndShortLived(t *testing.T) {
	for _, tool := range []string{"mongodump", "mongorestore"} {
		for _, fail := range []bool{false, true} {
			password := " private-fixture: #带 空格\nmore "
			var path string
			task := TaskSpec{Name: "test", Type: "mongodb", TempDir: t.TempDir(), Database: DatabaseSpec{User: "app", Password: password, Names: []string{"app"}}}
			exec := &fakeCommandExecutor{runFunc: func(name string, args []string, opts CommandOptions) error {
				if name != tool || argIndex(args, "--password") >= 0 || strings.Contains(strings.Join(args, " "), "private-fixture") {
					t.Fatal("password in command line")
				}
				i := argIndex(args, "--config")
				if i < 0 || i+1 >= len(args) {
					t.Fatal("missing config")
				}
				path = args[i+1]
				stat, err := os.Stat(path)
				if err != nil || runtime.GOOS != "windows" && stat.Mode().Perm()&0077 != 0 {
					t.Fatal("config permissions")
				}
				body, err := os.ReadFile(path)
				var config map[string]string
				if err != nil || yaml.Unmarshal(body, &config) != nil || len(config) != 1 || config["password"] != password {
					t.Fatal("credential changed")
				}
				if fail {
					if _, err := io.WriteString(opts.Stderr, password); err != nil {
						return err
					}
					return errors.New(password)
				}
				if opts.Stdout != nil {
					_, err = io.WriteString(opts.Stdout, "bson archive")
				}
				return err
			}}
			runner := NewMongoDBRunner(exec)
			var err error
			if tool == "mongodump" {
				_, err = runner.Run(t.Context(), task, NopLogWriter{})
			} else {
				err = runner.Restore(t.Context(), task, filepathJoinTempFile(t, "input.archive", "bson archive"), NopLogWriter{})
			}
			if (err != nil) != fail || err != nil && strings.Contains(err.Error(), "private-fixture") {
				t.Fatalf("%s failed=%t: unexpected diagnostics", tool, fail)
			}
			if _, err := os.Stat(path); path == "" || !errors.Is(err, os.ErrNotExist) {
				t.Error("temporary config was not removed")
			}
		}
	}
}

func TestMongoDBCredentialsNoPlaintextFallback(t *testing.T) {
	executor := &fakeCommandExecutor{}
	runner := NewMongoDBRunner(executor)
	task := TaskSpec{Database: DatabaseSpec{User: "fixture", Password: "fixture"}}
	badDir := filepathJoinTempFile(t, "regular-file", "fixture")
	if err := runner.runTool(context.Background(), "mongodump", nil, task, badDir, CommandOptions{}); err == nil || executor.lastName != "" {
		t.Fatal("ran without private config")
	}
}
