package repository

import (
	"testing"

	"backupx/server/internal/model"
)

func TestLoginOTPChannelMigration(t *testing.T) {
	repo := newNotificationTestRepository(t)
	db := repo.db
	// 使用隔离库还原旧表，无指定渠道的历史记录不能被推断为登录投递渠道。
	if err := db.Migrator().DropIndex(&model.Notification{}, "idx_login_otp_type"); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropColumn(&model.Notification{}, "LoginOTP"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"backups", "alerts"} {
		if err := db.Exec("INSERT INTO notifications (name,type,config_ciphertext) VALUES (?, 'webhook','fixture')", name).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := db.AutoMigrate(&model.Notification{}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.List(t.Context())
	if err != nil || len(rows) != 2 || rows[0].LoginOTP || rows[1].LoginOTP {
		t.Fatalf("unexpected defaults after upgrade: %v", err)
	}
	if err := db.Model(&rows[0]).Update("login_otp", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&rows[1]).Update("login_otp", true).Error; err == nil {
		t.Fatal("accepted a second login webhook")
	}
	email := model.Notification{Type: "email", Name: "mail", ConfigCiphertext: "fixture", LoginOTP: true}
	if err := db.Create(&email).Error; err != nil {
		t.Fatal(err)
	}
}
