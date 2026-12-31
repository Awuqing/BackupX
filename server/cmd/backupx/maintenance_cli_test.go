package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"backupx/server/internal/database"
	"backupx/server/internal/model"
	"backupx/server/internal/storage/codec"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

const cliTestKey = "test-only-maintenance-key"

func maintenanceDatabase(t *testing.T) (*gorm.DB, string, string) {
	t.Helper()
	dir := t.TempDir()
	uri, err := database.FileURI(filepath.Join(dir, "维护 #1.db"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(sqlite.Open(uri.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	cfg := filepath.Join(dir, "maintenance.yaml")
	if err := os.WriteFile(cfg, []byte("server:\n  mode: test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// 覆盖环境变量，确保测试命令始终只使用临时数据库。
	t.Setenv("BACKUPX_DATABASE_PATH", uri.String()+"?mode=rwc")
	t.Setenv("BACKUPX_SECURITY_ENCRYPTION_KEY", cliTestKey)
	return db, cfg, uri.String()
}

func TestExistingDatabaseRestrictsURIModes(t *testing.T) {
	db, _, uri := maintenanceDatabase(t)
	if err := db.Exec("CREATE TABLE probe (value TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"file:%zz", uri + "?mode=%zz", uri + "?mode=ro", uri + "?mode=memory"} {
		if err := withExistingDatabase(path, true, func(*gorm.DB) error {
			t.Fatalf("invalid write URI accepted: %s", path)
			return nil
		}); err == nil {
			t.Errorf("missing URI error for %s", path)
		}
	}
	for _, mode := range []string{"ro", "rw", "rwc"} {
		err := withExistingDatabase(uri+"?mode="+mode, false, func(read *gorm.DB) error {
			if err := read.Exec("INSERT INTO probe VALUES ('unexpected')").Error; err == nil {
				t.Fatal("inspection obtained write access")
			}
			var count int
			if err := read.Raw("SELECT count(*) FROM probe").Scan(&count).Error; err != nil || count != 0 {
				t.Fatalf("read-only inspection: %d, %v", count, err)
			}
			return io.ErrClosedPipe
		})
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("%s: lost callback error: %v", mode, err)
		}
	}
}

func TestMaintenanceCommandsValidateOptionsBeforeLoadingConfig(t *testing.T) {
	missing := []string{"--config", filepath.Join(t.TempDir(), "missing.yaml")}
	for _, run := range []func([]string) error{runOTPChannels, runArchiveConflicts} {
		if err := run(missing); err == nil || !strings.Contains(err.Error(), "read config") {
			t.Fatalf("missing config: %v", err)
		}
		if err := run(append(missing, "extra")); err == nil || !strings.Contains(err.Error(), "额外参数") {
			t.Fatalf("extra positional argument: %v", err)
		}
	}
	for _, opts := range [][]string{
		{"--assign", "1"},
		{"--endpoint-stdin"},
		{"--check", "--assign", "1", "--endpoint-stdin"},
		{"--previous-id", "2"},
	} {
		if err := runOTPChannels(append(missing, opts...)); err == nil || !strings.Contains(err.Error(), "--assign") {
			t.Fatalf("incompatible options %v: %v", opts, err)
		}
	}
	if _, err := readOTPEndpoint(iotest.ErrReader(io.ErrClosedPipe)); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("stdin error lost: %v", err)
	}
}

func TestArchiveConflictsCommandChecksExistingDatabase(t *testing.T) {
	db, cfg, _ := maintenanceDatabase(t)
	args := []string{"--config", cfg, "--check"}
	if err := runArchiveConflicts(args); err == nil || !strings.Contains(err.Error(), "核对归档路径失败") {
		t.Fatalf("accepted uninitialized database: %v", err)
	}
	for _, stmt := range []string{
		"CREATE TABLE backup_records(id INTEGER PRIMARY KEY,task_id INTEGER,storage_target_id INTEGER,storage_path TEXT,status TEXT,storage_upload_results TEXT)",
		"CREATE TABLE replication_records(backup_record_id INTEGER,dest_target_id INTEGER,storage_path TEXT,status TEXT)",
		"INSERT INTO backup_records VALUES(1,1,3,'archive','success',NULL), (2,2,4,'archive','success',NULL)",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := runArchiveConflicts(args); err != nil {
		t.Fatalf("same key on separate targets: %v", err)
	}
	if err := db.Exec("UPDATE backup_records SET storage_target_id=3 WHERE id=2").Error; err != nil {
		t.Fatal(err)
	}
	if err := runArchiveConflicts(args); err == nil || !strings.Contains(err.Error(), "请保留") {
		t.Fatalf("conflict on the same target: %v", err)
	}
	if err := runArchiveConflicts(args[:2]); err != nil {
		t.Fatalf("report-only mode: %v", err)
	}
}

func TestOTPChannelsCommandAssignAndRecheck(t *testing.T) {
	db, cfg, _ := maintenanceDatabase(t)
	if err := db.AutoMigrate(&model.User{}, &model.Notification{}, &model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Username: "fixture", SMSOTPEnabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://sms.invalid/offline-test"
	encrypted, err := codec.NewConfigCipher(cliTestKey).EncryptJSON(map[string]any{"url": endpoint})
	if err != nil {
		t.Fatal(err)
	}
	target := &model.Notification{Name: "fixture", Type: "webhook", Enabled: true, ConfigCiphertext: encrypted}
	if err := db.Create(target).Error; err != nil {
		t.Fatal(err)
	}
	check := []string{"--config", cfg, "--check"}
	if err := runOTPChannels(check); err == nil || !strings.Contains(err.Error(), "未指定") {
		t.Fatalf("missing login channel: %v", err)
	}
	assign := func(input string) error {
		t.Helper()
		stdin, err := os.CreateTemp(t.TempDir(), "endpoint-")
		if err != nil {
			t.Fatal(err)
		}
		defer stdin.Close()
		if _, err := stdin.WriteString(input); err != nil {
			t.Fatal(err)
		}
		if _, err := stdin.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		prev := os.Stdin
		os.Stdin = stdin
		defer func() { os.Stdin = prev }()
		return runOTPChannels([]string{"--config", cfg, "--assign", fmt.Sprint(target.ID), "--endpoint-stdin"})
	}
	for _, invalid := range []string{"\r\n", "https://other.invalid\n"} {
		if err := assign(invalid); err == nil {
			t.Fatal("invalid assignment succeeded")
		}
	}
	if err := assign(endpoint + "\r\n"); err != nil {
		t.Fatal(err)
	}
	if err := runOTPChannels(check); err != nil {
		t.Fatalf("assigned channel not persisted: %v", err)
	}
	var audits []model.AuditLog
	if err := db.Find(&audits).Error; err != nil || len(audits) != 1 || audits[0].Action != "otp_assign" || audits[0].TargetID != fmt.Sprint(target.ID) {
		t.Fatalf("expected exactly one successful channel assignment, got %d audit entries: %v", len(audits), err)
	}
}
