package rclone

import (
	"slices"
	"strings"
	"testing"

	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
)

func TestFTPRemoteUsesExplicitTLSOnly(t *testing.T) {
	cfg := storage.FTPConfig{Host: "ftp.example.invalid", UseTLS: true}
	remote, err := ftpRemote(cfg)
	if err != nil || !strings.Contains(remote, ",port=21,") || !strings.Contains(remote, ",explicit_tls=true:") || strings.Contains(remote, ",tls=") {
		t.Fatal("expected explicit FTPS on port 21")
	}
	cfg.UseTLS = false
	cfg.Port = 2121
	remote, err = ftpRemote(cfg)
	if err != nil || !strings.Contains(remote, ",port=2121,") || strings.Contains(remote, "tls=") {
		t.Fatal("expected FTP on custom port")
	}
	for _, port := range []int{-1, 65536} {
		cfg.Port = port
		if _, err := ftpRemote(cfg); err == nil {
			t.Fatalf("accepted port %d", port)
		}
	}
}

func TestBackendSensitiveOptionsAreMaskedSeparatelyFromPasswords(t *testing.T) {
	factory := NewBackendFactory("sftp")
	sensitive := factory.SensitiveFields()
	for _, key := range []string{"pass", "key_pem", "host", "user"} {
		if !slices.Contains(sensitive, key) {
			t.Fatalf("missing sensitive option %s", key)
		}
	}
	masked := codec.MaskConfig(map[string]any{"key_pem": "fixture", "port": "22"}, sensitive)
	if !codec.IsMaskedString(masked["key_pem"].(string)) || masked["port"] != "22" {
		t.Fatal("unexpected redaction")
	}
	for _, backend := range ListBackends() {
		if backend.Name != "sftp" {
			continue
		}
		for _, opt := range backend.Options {
			if opt.Key == "key_pem" {
				if !opt.Sensitive || opt.IsPassword {
					t.Fatal("non-password option lost its sensitivity flag")
				}
				return
			}
		}
	}
	t.Fatal("missing sftp key metadata")
}
