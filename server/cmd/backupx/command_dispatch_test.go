package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/security"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func runMaintenanceMain(t *testing.T, input string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	src, err := os.CreateTemp(dir, "input-")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	dst, err := os.CreateTemp(dir, "output-")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	argv, flags, stdin, stdout := os.Args, flag.CommandLine, os.Stdin, os.Stdout
	defer func() { os.Args, flag.CommandLine, os.Stdin, os.Stdout = argv, flags, stdin, stdout }()
	flag.CommandLine = flag.NewFlagSet("backupx", flag.ContinueOnError)
	os.Args, os.Stdin, os.Stdout = append([]string{"backupx"}, args...), src, dst
	main()
	if _, err := dst.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(dst)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}

func TestCLIReportsVersionBeforeOpeningConfig(t *testing.T) {
	got := runMaintenanceMain(t, "", "--version", "--config", filepath.Join(t.TempDir(), "missing.yaml"))
	if got != version {
		t.Fatalf("got version %q", got)
	}
}

func TestCLIMaintenanceDispatchUsesConfiguredDatabase(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "dispatch.db")
	cfg := filepath.Join(dir, "dispatch.yaml")
	if err := os.WriteFile(cfg, []byte("server:\n  mode: test\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BACKUPX_DATABASE_PATH", dbPath)
	t.Setenv("BACKUPX_SECURITY_ENCRYPTION_KEY", "dispatch-test-key")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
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
	if err := db.AutoMigrate(&model.User{}, &model.Notification{}, &model.BackupRecord{}, &model.ReplicationRecord{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{Username: "operator", Role: "admin", PasswordHash: "fixture", SessionVersion: 7}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ command, expected string }{{"archive-conflicts", "未发现"}, {"otp-channels", "使用邮件验证码 0 个"}} {
		got := runMaintenanceMain(t, "", tc.command, "--config", cfg, "--check")
		if !strings.Contains(got, tc.expected) {
			t.Fatalf("unexpected %s output: %q", tc.command, got)
		}
	}
	const replacement = "test-only-password-31"
	message := runMaintenanceMain(t, replacement+"\r\n", "reset-password", "--config", cfg, "--username", user.Username, "--password-stdin")
	if strings.Contains(message, replacement) || !strings.Contains(message, user.Username) {
		t.Fatal("expected account confirmation without the password")
	}
	var saved model.User
	if err := db.First(&saved, user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.SessionVersion != 8 || security.ComparePassword(saved.PasswordHash, replacement) != nil {
		t.Fatal("command did not update the temporary account and revoke its session")
	}
}

func TestCLIExplicitAgentConfigOverridesEnvironment(t *testing.T) {
	t.Setenv("BACKUPX_AGENT_MASTER", "http://127.0.0.1:19001")
	t.Setenv("BACKUPX_AGENT_TOKEN", "test-token")
	t.Setenv("BACKUPX_AGENT_TOKEN_FILE", "")
	fromEnv, err := loadAgentConfig("")
	if err != nil || fromEnv.Master != "http://127.0.0.1:19001" {
		t.Fatalf("environment not loaded: %v", err)
	}
	path := filepath.Join(t.TempDir(), "agent.yaml")
	if err := os.WriteFile(path, []byte("master: http://127.0.0.1:19002\ntoken: test-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := loadAgentConfig(path)
	if err != nil || file.Master != "http://127.0.0.1:19002" {
		t.Fatalf("explicit file not loaded: %v", err)
	}
}
