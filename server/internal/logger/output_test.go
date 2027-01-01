package logger

import (
	"os"
	"path/filepath"
	"testing"

	"backupx/server/internal/config"
	"go.uber.org/zap/zapcore"
)

func TestLoggerDirectoryAndLevel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	for _, tc := range []struct {
		name  string
		level zapcore.Level
	}{{" DEBUG ", zapcore.DebugLevel}, {"Warn", zapcore.WarnLevel}, {"unknown", zapcore.InfoLevel}} {
		log, err := New(config.LogConfig{Level: tc.name, File: filepath.Join(dir, "service.log")})
		if err != nil {
			t.Fatal(err)
		}
		if log.Level() != tc.level {
			t.Errorf("level %q: %v", tc.name, log.Level())
		}
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("missing log directory: %v", err)
	}
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("kept"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(config.LogConfig{File: filepath.Join(blocker, "log")}); err == nil {
		t.Fatal("accepted file as parent directory")
	}
}
