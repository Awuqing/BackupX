package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"backupx/server/internal/notify"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
	"gorm.io/gorm"
)

func readOTPEndpoint(in io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(in, 4099))
	if err != nil {
		return "", err
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if len(value) > 4096 || strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("请从标准输入提供一行完整的接收地址，长度不超过 4096 字节")
	}
	return strings.TrimSpace(value), nil
}

// 管理员无法通过旧投递方式登录时，可从服务器本机明确指定既有渠道。
// 和管理接口共用同一套接收方校验，操作与审计必须一起提交。
func assignOTPChannel(db *gorm.DB, cfg config.SecurityConfig, id, previous uint, endpoint string) error {
	ctx := context.Background()
	if !db.Migrator().HasColumn(&model.Notification{}, "login_otp") {
		return errors.New("请先完成新版服务首次启动和表结构升级")
	}
	cipher, err := service.ExistingConfigCipher(ctx, cfg, repository.NewSystemConfigRepository(db))
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		repo := repository.NewNotificationRepository(tx)
		row, err := repo.FindByID(ctx, id)
		if err != nil {
			return err
		}
		if row == nil {
			return errors.New("找不到指定的渠道")
		}
		svc := service.NewNotificationService(repo, notify.NewRegistry(notify.NewEmailNotifier(), notify.NewWebhookNotifier()), cipher)
		enabled := true
		if err := svc.SetLoginOTP(ctx, id, service.LoginOTPChannelInput{
			Enabled: &enabled, PreviousID: &previous, ExpectedUpdatedAt: row.UpdatedAt, Endpoint: endpoint,
		}); err != nil {
			return err
		}
		entry := model.AuditLog{Username: "CLI", Category: "notification", Action: "otp_assign", TargetType: "notification", TargetID: fmt.Sprint(id), Detail: fmt.Sprintf("离线指定登录投递渠道，原渠道 ID %d", previous)}
		return tx.Create(&entry).Error
	})
}
