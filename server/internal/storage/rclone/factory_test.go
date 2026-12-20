package rclone

import (
	"slices"
	"testing"

	"backupx/server/internal/storage/codec"
)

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
