package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMySQLPITRMetadataFailuresAndStatusFallback(t *testing.T) {
	ctx := t.Context()
	task := DatabaseSpec{Host: " DB ", Port: 3306}
	const meta = "id\t2026-05-01 02:00:00\t1"
	for _, tc := range []struct {
		name, metadata, status string
		wantOK                 bool
	}{
		{"query failure", "", "", false},
		{"disabled", "id\t2026-05-01 02:00:00\t0", "", false},
		{"invalid time", "id\tunknown\t1", "", false},
		{"status unavailable", meta, "", false},
		{"missing position", meta, "bin.001", false},
		{"invalid position", meta, "bin.001 3", false},
		{"fallback", meta, "bin.001 42", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fallback bool
			exec := &fakeCommandExecutor{runFunc: func(_ string, args []string, o CommandOptions) error {
				var data string
				switch args[len(args)-1] {
				case "SELECT @@server_uuid, UTC_TIMESTAMP(), @@global.log_bin":
					data = tc.metadata
				case "SHOW BINARY LOG STATUS":
					return errors.New("legacy server")
				case "SHOW MASTER STATUS":
					fallback = true
					data = tc.status
				default:
					t.Fatalf("unexpected query %v", args)
				}
				if data == "" {
					return io.ErrUnexpectedEOF
				}
				_, err := io.WriteString(o.Stdout, data)
				return err
			}}
			cp, err := NewMySQLRunner(exec).checkpoint(ctx, task)
			if !tc.wantOK {
				if err == nil || cp != nil {
					t.Fatalf("accepted %+v", cp)
				}
				return
			}
			if err != nil || !fallback || cp.EndPosition != 42 || cp.Source != "db:3306" || cp.EndFile != "bin.001" {
				t.Fatalf("checkpoint %+v, %v", cp, err)
			}
		})
	}
}

func TestMySQLPITRFailedCaptureCleansTempDir(t *testing.T) {
	at := time.Date(2026, 5, 1, 1, 0, 0, 0, time.UTC)
	for _, scenario := range []string{"tool", "scope", "metadata", "dump", "missing coordinate", "overflow", "server changed", "bad base", "list failure", "missing size", "invalid size", "download", "absent file"} {
		t.Run(scenario, func(t *testing.T) {
			task := TaskSpec{TempDir: t.TempDir(), MySQLPITR: true, Database: DatabaseSpec{Host: "db", Port: 3306, Names: []string{"*"}}}
			exec := &fakeCommandExecutor{}
			switch scenario {
			case "tool":
				exec.lookupErr = os.ErrNotExist
			case "scope":
				task.Database.Names = []string{"partial"}
			case "bad base":
				task.MySQLBase = &MySQLCheckpoint{}
			case "list failure", "missing size", "invalid size", "download", "absent file":
				task.MySQLBase = &MySQLCheckpoint{ServerUUID: "id", Source: "db:3306", StartFile: "bin.001", EndFile: "bin.001", StartPosition: 4, EndPosition: 4, CapturedAt: at, BaselineAt: at, Full: true}
			}
			dumped := false
			exec.runFunc = func(tool string, args []string, opts CommandOptions) error {
				var out string
				switch tool {
				case "mysqlbinlog":
					if scenario == "absent file" {
						return nil
					}
					return io.ErrUnexpectedEOF
				case "mysqldump":
					dumped = true
					switch scenario {
					case "dump":
						return io.ErrShortWrite
					case "missing coordinate":
						out = "-- no binary log coordinate"
					case "overflow":
						out = "-- CHANGE MASTER TO MASTER_LOG_FILE='bin.001', MASTER_LOG_POS=999999999999999999999;"
					default:
						out = "-- CHANGE MASTER TO MASTER_LOG_FILE='bin.001', MASTER_LOG_POS=4;"
					}
				case "mysql":
					switch args[len(args)-1] {
					case "SELECT @@server_uuid, UTC_TIMESTAMP(), @@global.log_bin":
						if scenario == "metadata" {
							return os.ErrPermission
						}
						out = "id\t2026-05-01 02:00:00\t1"
						if dumped && scenario == "server changed" {
							out = "new\t2026-05-01 02:00:00\t1"
						}
					case "SHOW BINARY LOG STATUS":
						out = "bin.001 12"
					case "SHOW BINARY LOGS":
						switch scenario {
						case "list failure":
							return os.ErrPermission
						case "missing size":
							out = "bin.001"
						case "invalid size":
							out = "bin.001 0"
						default:
							out = "bin.001 12"
						}
					default:
						t.Fatalf("unexpected query: %v", args)
					}
				default:
					t.Fatalf("unexpected client %q", tool)
				}
				_, err := io.WriteString(opts.Stdout, out)
				return err
			}
			result, err := NewMySQLRunner(exec).Run(t.Context(), task, NopLogWriter{})
			if err == nil || result != nil {
				t.Fatalf("unexpected result: %+v, %v", result, err)
			}
			files, err := os.ReadDir(task.TempDir)
			if err != nil || len(files) != 0 {
				t.Fatalf("temporary data after failed capture: %v, %v", files, err)
			}
		})
	}
}

func TestMySQLRestorePreflightRejectsInvalidInputs(t *testing.T) {
	ctx := t.Context()
	at := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	cp := MySQLCheckpoint{ServerUUID: "id", Source: "db:3306", StartFile: "bin.001", EndFile: "bin.001", StartPosition: 4, EndPosition: 24, CapturedAt: at.Add(time.Hour), BaselineAt: at, Files: []string{"bin.001"}}
	encoded, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"not an archive", "missing metadata", "broken metadata", "invalid checkpoint", "tool missing", "decode"} {
		t.Run(mode, func(t *testing.T) {
			source := t.TempDir()
			diffWrite(t, filepath.Join(source, "bin.001"), "binary")
			path := filepath.Join(t.TempDir(), "backup.pitr.tar")
			exec := &fakeCommandExecutor{runFunc: func(tool string, args []string, opts CommandOptions) error {
				if tool != "mysqlbinlog" {
					t.Fatalf("unexpected database invocation: %s", tool)
				}
				return io.ErrUnexpectedEOF
			}}
			switch mode {
			case "not an archive":
				diffWrite(t, path, "broken")
			case "missing metadata":
			case "broken metadata":
				diffWrite(t, filepath.Join(source, "checkpoint.json"), "{")
			case "invalid checkpoint":
				diffWrite(t, filepath.Join(source, "checkpoint.json"), "{}")
			default:
				diffWrite(t, filepath.Join(source, "checkpoint.json"), string(encoded))
				if mode == "tool missing" {
					exec.lookupErr = os.ErrNotExist
				}
			}
			if mode != "not an archive" {
				if err := packageBackupFiles(ctx, source, path, NopLogWriter{}); err != nil {
					t.Fatal(err)
				}
			}
			got, err := NewMySQLRunner(exec).PrepareRestore(ctx, TaskSpec{}, path, NopLogWriter{})
			if err == nil || got != "" {
				t.Fatalf("prepared %q, %v", got, err)
			}
			if mode == "decode" && !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("unexpected decoding failure: %v", err)
			}
		})
	}
	cp.EndPosition = 3
	if cp.Validate() == nil {
		t.Fatal("accepted position before file header")
	}
	cp.StartPosition, cp.EndPosition = 12, 4
	if cp.Validate() == nil {
		t.Fatal("accepted decreasing binlog position")
	}
	cp.EndFile = "bin.003"
	cp.Files = []string{"bin.001", "invalid", "bin.003"}
	if cp.Validate() == nil || consecutiveBinlog("first.001", "other.002") {
		t.Fatal("accepted invalid log sequence")
	}
	if MySQLFullInterval("{\"fullIntervalHours\":6}") != 6*time.Hour {
		t.Fatal("ignored custom baseline interval")
	}
}

func TestSQLServerRestorePreflightAndCompletion(t *testing.T) {
	ctx := t.Context()
	task := sqlServerTestSpec(t)
	runner := NewSQLServerRunner()
	runner.helperPath = filepath.Join(t.TempDir(), "missing-worker")
	empty := filepath.Join(task.TempDir, "empty.bak")
	diffWrite(t, empty, "")
	artifact := filepath.Join(task.TempDir, "fixture.bak")
	diffWrite(t, artifact, "VDI backup data")
	for _, path := range []string{task.TempDir, empty, filepath.Join(task.TempDir, "missing.bak"), artifact} {
		if err := runner.Restore(ctx, task, path, NopLogWriter{}); err == nil {
			t.Errorf("accepted %s", path)
		}
	}
	invalid := task
	invalid.Database.ExtraConfig = "{\"instanceName\":\"too-long-instance-name\"}"
	if _, err := runner.Run(ctx, invalid, NopLogWriter{}); err == nil {
		t.Fatal("accepted invalid instance")
	}
	if err := runner.Restore(ctx, invalid, artifact, NopLogWriter{}); err == nil {
		t.Fatal("restore accepted invalid instance")
	}
	invalid = task
	invalid.TempDir = artifact
	if _, err := runner.Run(ctx, invalid, NopLogWriter{}); err == nil {
		t.Fatal("accepted file as temporary directory")
	}

	worker, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(task.TempDir, "ready")
	t.Setenv("BACKUPX_TEST_SQLVDI_SCENARIO", "success")
	t.Setenv("BACKUPX_TEST_SQLVDI_MARKER", marker)
	runner.helperPath = worker
	runner.execSQL = func(_ context.Context, _ DatabaseSpec, _ SQLServerOptions, query, device string) error {
		if !strings.HasPrefix(query, "RESTORE DATABASE [app]]db]") || strings.Contains(query, "REPLACE") || !strings.HasPrefix(device, "BackupX-") {
			return errors.New("invalid restore command")
		}
		return os.WriteFile(marker, nil, 0o600)
	}
	if err := runner.Restore(ctx, task, artifact, NopLogWriter{}); err != nil {
		t.Fatal(err)
	}
}

func TestVDIWorkerFragmentedReadyAndBoundedDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		parts []string
		ok    bool
	}{
		{[]string{"BACKUPX_", "SQLVDI_READY", "\n"}, true},
		{[]string{strings.Repeat("x", 128), "\n"}, false},
	} {
		w := vdiReadyWriter{ready: make(chan error, 2)}
		for _, part := range tc.parts {
			if _, err := w.Write([]byte(part)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.Write([]byte("ignored\n")); err != nil {
			t.Fatal(err)
		}
		if len(w.ready) != 1 {
			t.Fatalf("expected one readiness result, got %d", len(w.ready))
		}
		if err := <-w.ready; (err == nil) != tc.ok {
			t.Fatalf("unexpected readiness: %v", err)
		}
	}
	var w vdiErrorWriter
	for _, size := range []int{1, 16384, 1} {
		if n, err := w.Write(bytes.Repeat([]byte{'x'}, size)); n != size || err != nil {
			t.Fatalf("%d, %v", n, err)
		}
	}
	if w.Len() != 16384 {
		t.Fatalf("diagnostic buffer size: %d", w.Len())
	}
}

func TestBackupFileSizeUnitBoundaries(t *testing.T) {
	for n, want := range map[int64]string{1023: "1023 B", 1 << 10: "1.00 KB", 1 << 20: "1.00 MB", 1 << 30: "1.00 GB"} {
		if got := formatFileSize(n); got != want {
			t.Errorf("%d = %q, want %q", n, got, want)
		}
	}
}
