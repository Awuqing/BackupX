package repository

import (
	"errors"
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

func TestLoginOTPDesignationIsAtomicAndGuardsInUseChannels(t *testing.T) {
	repo := newNotificationTestRepository(t)
	ctx := t.Context()
	create := func(name string, active bool) *model.Notification {
		item := &model.Notification{Name: name, Type: "webhook", ConfigCiphertext: "fixture", Enabled: active, LoginOTP: true}
		if err := repo.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
		if item.LoginOTP {
			t.Fatal("ordinary create assigned an OTP channel")
		}
		return item
	}
	get := func(id uint) *model.Notification {
		item, err := repo.FindByID(ctx, id)
		if err != nil || item == nil {
			t.Fatalf("missing channel: %v", err)
		}
		return item
	}
	first, second, paused := create("first", true), create("second", true), create("paused", false)
	if err := repo.SetLoginOTP(ctx, first, 0, true); err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(ctx, first); err == nil {
		t.Fatal("ordinary update changed a login channel")
	}
	if err := repo.Delete(ctx, first.ID); err == nil {
		t.Fatal("ordinary delete removed a login channel")
	}
	if err := repo.SetLoginOTP(ctx, second, 0, true); !errors.Is(err, ErrLoginOTPChanged) {
		t.Fatalf("stale previous ID: %v", err)
	}
	if err := repo.SetLoginOTP(ctx, paused, first.ID, true); !errors.Is(err, ErrLoginOTPChanged) {
		t.Fatalf("accepted paused channel: %v", err)
	}
	stale := *second
	second.Name = "updated"
	if err := repo.Update(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetLoginOTP(ctx, &stale, first.ID, true); !errors.Is(err, ErrLoginOTPChanged) {
		t.Fatalf("accepted stale recipient: %v", err)
	}
	if !get(first.ID).LoginOTP || get(second.ID).LoginOTP {
		t.Fatal("replacement lost previous channel")
	}
	user := &model.User{Username: "operator", PasswordHash: "local", Role: model.UserRoleOperator, SMSOTPEnabled: true}
	if err := repo.db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SetLoginOTP(ctx, get(first.ID), first.ID, false); !errors.Is(err, ErrLoginOTPInUse) {
		t.Fatalf("unassigned active account: %v", err)
	}
	if err := repo.SetLoginOTP(ctx, get(second.ID), first.ID, true); err != nil {
		t.Fatal(err)
	}
	if get(first.ID).LoginOTP || !get(second.ID).LoginOTP {
		t.Fatal("replacement not applied")
	}
	if err := repo.db.Model(user).Update("sms_otp_enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.SetLoginOTP(ctx, get(second.ID), second.ID, false); err != nil {
		t.Fatal(err)
	}
	if get(second.ID).LoginOTP {
		t.Fatal("failed to clear unused binding")
	}
}
