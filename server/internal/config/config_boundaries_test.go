package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestExplicitEmptySettingsUseOperationalDefaults(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	for _, key := range []string{"SERVER_HOST", "SERVER_PORT", "SERVER_MODE", "SERVER_TRUSTED_PROXIES", "SERVER_EXTERNAL_URL", "DATABASE_PATH", "SECURITY_JWT_EXPIRE", "BACKUP_TEMP_DIR", "BACKUP_MAX_CONCURRENT", "BACKUP_RETRIES", "LOG_LEVEL", "LOG_FILE", "LOG_MAX_SIZE", "LOG_MAX_AGE", "LOG_MAX_BACKUPS"} {
		t.Setenv("BACKUPX_"+key, "")
	}
	const settings = `server:
  host: ""
  port: 0
  mode: ""
  trusted_proxies: ["127.0.0.1, 192.0.2.0/24"]
database:
  path: ""
security:
  jwt_expire: ""
backup:
  temp_dir: ""
  max_concurrent: -1
  retries: -3
log:
  level: ""
  file: ""
  max_size: -1
  max_backups: -1
  max_age: -1
`
	if err := os.WriteFile(file, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if got.Address() != "0.0.0.0:8340" || got.Server.Mode != "release" || !slices.Equal(got.Server.TrustedProxies, []string{"127.0.0.1", "192.0.2.0/24"}) {
		t.Errorf("server defaults: %+v", got.Server)
	}
	if got.Database.Path != "./data/backupx.db" || got.Backup.TempDir != "/tmp/backupx" || got.Backup.MaxConcurrent != 2 || got.Backup.Retries != 10 {
		t.Errorf("unexpected paths or limits: %s, %+v", got.Database.Path, got.Backup)
	}
	if got.Log != (LogConfig{File: "./data/backupx.log", Level: "info", MaxSize: 100, MaxBackups: 3, MaxAge: 30}) {
		t.Errorf("log defaults: %+v", got.Log)
	}
	if got.Security.JWTExpire != "24h" || MustJWTDuration(SecurityConfig{JWTExpire: "bad"}) != 24*time.Hour {
		t.Fatal("incorrect fallback duration")
	}
}

func TestConfigSearchReportsMalformedFile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("BACKUPX_SERVER_PORT", "")
	for _, tc := range []struct{ body, stage string }{{"server: [", "read config"}, {"server:\n  port: not-a-port\n", "decode config"}} {
		if err := os.WriteFile("config.yaml", []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(""); err == nil || !strings.Contains(err.Error(), tc.stage) {
			t.Errorf("wanted %s error, got %v", tc.stage, err)
		}
	}
}
