package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/security"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestReadResetPassword(t *testing.T) {
	for _, tc := range []struct {
		input, flag string
		stdin       bool
		want        string
	}{
		{"", "compatibility", false, "compatibility"},
		{"  has spaces  \r\n", "", true, "  has spaces  "},
		{strings.Repeat("字", 24) + "\r\n", "", true, strings.Repeat("字", 24)},
		{"long-enough", "", true, "long-enough"},
		{"long-enough\nsecond\n", "", true, ""},
		{strings.Repeat("x", 80), "", true, ""},
		{"long-enough", "other-password", true, ""},
		{"", "", false, ""},
		{"", "", true, ""},
	} {
		value, err := readResetPassword(strings.NewReader(tc.input), tc.flag, tc.stdin)
		if value != tc.want || (err == nil) != (tc.want != "") {
			t.Fatalf("stdin=%t, input bytes=%d, unexpected password handling: %v", tc.stdin, len(tc.input), err)
		}
	}
}

func TestCLIResetNeverCreatesMissingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	if err := resetExistingDatabase(path, "admin", "local-test-password"); err == nil {
		t.Fatal("accepted missing database")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected file: %v", err)
	}
}

func TestCLIResetRevokesSessionsWithoutChangingPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "测试 #2.db")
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
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewUserRepository(db)
	original := model.User{Username: "editor", PasswordHash: "initial", DisplayName: "Operator", Role: model.UserRoleOperator, SessionVersion: 4,
		TrustedDevices: "trusted", OutOfBandOTPCiphertext: "otp", WebAuthnChallengeCiphertext: "challenge", WebAuthnCredentials: "passkey",
		TwoFactorEnabled: true, TwoFactorSecretCiphertext: "mfa"}
	if err := repo.Create(t.Context(), &original); err != nil {
		t.Fatal(err)
	}
	const password = "local-test-password"
	if err := resetExistingDatabase(path, original.Username, password); err != nil {
		t.Fatal(err)
	}
	if active, err := repo.SessionActive(t.Context(), original.ID, original.Username, original.Role, 4); err != nil || active {
		t.Fatalf("session: %t %v", active, err)
	}
	user, err := repo.FindByID(t.Context(), original.ID)
	if err != nil || user == nil {
		t.Fatalf("read account: %v", err)
	}
	if user.SessionVersion != 5 || user.TrustedDevices != "" || user.WebAuthnChallengeCiphertext != "" || user.OutOfBandOTPCiphertext != "" {
		t.Fatal("old login or challenge still valid")
	}
	if user.Disabled || user.Role != original.Role || !user.TwoFactorEnabled || user.WebAuthnCredentials != "passkey" || user.TwoFactorSecretCiphertext != "mfa" {
		t.Fatal("permissions or MFA changed")
	}
	if err := security.ComparePassword(user.PasswordHash, password); err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(t.Context(), &original); err == nil {
		t.Fatal("accepted stale account update")
	}
	if err := resetAccountPassword(db, "missing", password); err == nil {
		t.Fatal("reset nonexistent account")
	}
}
