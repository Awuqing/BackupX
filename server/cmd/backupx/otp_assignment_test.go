package main

import (
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage/codec"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestAssignOTPChannelRequiresExactEndpointAndAudit(t *testing.T) {
	for _, raw := range []string{"", "one\ntwo", strings.Repeat("x", 4097) + "\n"} {
		if _, err := readOTPEndpoint(strings.NewReader(raw)); err == nil {
			t.Fatal("accepted missing or ambiguous endpoint")
		}
	}
	path := filepath.Join(t.TempDir(), "channels.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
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
	if err := db.AutoMigrate(&model.Notification{}); err != nil {
		t.Fatal(err)
	}
	cfg := config.SecurityConfig{EncryptionKey: "test-only-key"}
	endpoint := "https://sms.invalid/private-test"
	encrypted, err := codec.NewConfigCipher(cfg.EncryptionKey).EncryptJSON(map[string]any{"url": endpoint})
	if err != nil {
		t.Fatal(err)
	}
	repo := repository.NewNotificationRepository(db)
	target := &model.Notification{Type: "webhook", Name: "gateway", Enabled: true, ConfigCiphertext: encrypted}
	if err := repo.Create(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	assign := func(value string) error {
		return withExistingDatabase(path, true, func(tx *gorm.DB) error { return assignOTPChannel(tx, cfg, target.ID, 0, value) })
	}
	if err := assign(endpoint); err == nil {
		t.Fatal("assignment without audit table succeeded")
	}
	if err := db.AutoMigrate(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	if err := assign("https://other.invalid"); err == nil || strings.Contains(err.Error(), "private-test") {
		t.Fatal("accepted unexpected endpoint or exposed its value")
	}
	if row, err := repo.FindLoginOTP(t.Context(), "webhook"); err != nil || row != nil {
		t.Fatal("failed assignment changed delivery")
	}
	if err := assign(endpoint); err != nil {
		t.Fatal(err)
	}
	var audit model.AuditLog
	if err := db.First(&audit).Error; err != nil || audit.Action != "otp_assign" || audit.Username != "CLI" || strings.Contains(audit.Detail, "private-test") {
		t.Fatal("invalid audit record")
	}
	if row, err := repo.FindLoginOTP(t.Context(), "webhook"); err != nil || row == nil || row.ID != target.ID {
		t.Fatal("missing assignment")
	}
}
