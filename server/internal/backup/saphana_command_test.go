package backup

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSAPHANAPrivateLoginForBackupAndRestore(t *testing.T) {
	for _, restore := range []bool{false, true} {
		for _, tc := range []struct {
			password string
			file     bool
		}{{"example-秘密!234", false}, {"example 'quoted' \"\\", true}, {"-example", true}} {
			dir := t.TempDir()
			called := false
			var config string
			executor := &fakeCommandExecutor{runFunc: func(name string, args []string, opts CommandOptions) error {
				called = true
				if name != "hdbsql" || argIndex(args, "-p") >= 0 || strings.Contains(strings.Join(args, " "), "example") || len(opts.Env) != 0 {
					t.Fatal("exposed HANA login")
				}
				raw, err := io.ReadAll(opts.Stdin)
				if err != nil {
					t.Fatal(err)
				}
				if tc.file {
					i := argIndex(args, "-optionsfile")
					if i < 0 || len(raw) > 0 || !strings.HasPrefix(args[i+1], dir+string(filepath.Separator)) {
						t.Fatal("expected private file")
					}
					config = args[i+1]
					info, err := os.Stat(config)
					if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
						t.Fatal("unexpected permissions")
					}
					raw, err = os.ReadFile(config)
					if err != nil {
						t.Fatal(err)
					}
				} else if argIndex(args, "-stdin") < 0 {
					t.Fatal("expected password on stdin")
				}
				if string(raw) != "-p "+tc.password+"\n" {
					t.Fatal("credential changed")
				}
				if _, err := io.WriteString(opts.Stderr, tc.password); err != nil {
					t.Fatal(err)
				}
				return errors.New(tc.password)
			}}
			log := &capturingLogWriter{}
			runner := NewSAPHANARunner(executor)
			task := TaskSpec{TempDir: dir, Database: DatabaseSpec{Names: []string{"FIN"}, User: "ops", Password: tc.password, ExtraConfig: `{"viaSystemDB":true,"maxRetries":1}`}}
			var err error
			if restore {
				artifact := writeTestTar(t, map[string][]byte{"hana_fin_20261218_000000_databackup_0_1": []byte("fixture")})
				err = runner.Restore(t.Context(), task, artifact, log)
			} else {
				_, err = runner.Run(t.Context(), task, log)
			}
			if err == nil || !called || strings.Contains(err.Error()+strings.Join(log.lines, " "), "example") {
				t.Fatal("failed command leaked a credential or was not attempted")
			}
			if config != "" {
				if _, err := os.Stat(config); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("credential file remains")
				}
			}
		}
	}
}

func TestSAPHANARejectsLegacyClientEvenAfterSuccessfulHelpExit(t *testing.T) {
	for _, help := range []string{"", "unknown option", "-stdin", "-optionsfile"} {
		exec := &fakeCommandExecutor{hanaHelp: &help}
		db := DatabaseSpec{Password: "fixture"}
		err := NewSAPHANARunner(exec).runHdbsql(t.Context(), db, 30013, "SYSTEMDB", "unused", t.TempDir(), 1, NopLogWriter{})
		if err == nil || !strings.Contains(err.Error(), "2.5") || exec.lastName != "" {
			t.Fatal("legacy client accepted")
		}
	}
}

func TestSAPHANASingleLineOptions(t *testing.T) {
	executor := &fakeCommandExecutor{}
	for _, password := range []string{"fixture\n-next", "fixture\r-next", "fixture\x00"} {
		err := NewSAPHANARunner(executor).runHdbsql(t.Context(), DatabaseSpec{Password: password}, 30015, "FIN", "unused", t.TempDir(), 1, NopLogWriter{})
		if err == nil || executor.lastName != "" {
			t.Fatal("invalid login reached client")
		}
	}
}
