package main

import (
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestOTPInspectionBeforeAndAfterUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "控制台 #1.db")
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
	if err := db.Create(&model.User{Username: "sensitive-member", Email: "private@example.org", EmailOTPEnabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE notifications (id INTEGER PRIMARY KEY, type TEXT, name TEXT, enabled INTEGER, config_ciphertext TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO notifications VALUES (1, 'email','delivery',1,'not-for-display')").Error; err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	inspect := func(check bool) error {
		out.Reset()
		return withExistingDatabase(path, false, func(read *gorm.DB) error {
			return inspectOTPChannels(read, &out, check)
		})
	}
	if err := inspect(false); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, value := range []string{"sensitive-member", "not-for-display", "private@example.org"} {
		if strings.Contains(text, value) {
			t.Fatal("CLI exposed private fields")
		}
	}
	if !strings.Contains(text, "未指定") || !strings.Contains(text, "#1 email") || db.Migrator().HasColumn(&model.Notification{}, "login_otp") {
		t.Fatal("preflight did not preserve the old table or warn")
	}
	if err := inspect(true); err == nil {
		t.Fatal("check accepted missing binding")
	}
	if err := db.Exec("ALTER TABLE notifications ADD COLUMN login_otp INTEGER DEFAULT 1").Error; err != nil {
		t.Fatal(err)
	}
	if err := inspect(true); err != nil || !strings.Contains(out.String(), "loginOtp=true") {
		t.Fatalf("post-upgrade check: %v", err)
	}
}
