package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"gorm.io/gorm"
)

func runOTPChannels(args []string) error {
	fs := flag.NewFlagSet("otp-channels", flag.ExitOnError)
	path := fs.String("config", "", "配置文件路径")
	check := fs.Bool("check", false, "存在依赖未指定渠道的启用账号时返回非零状态")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("不支持额外参数")
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	return withExistingDatabase(cfg.Database.Path, false, func(db *gorm.DB) error {
		return inspectOTPChannels(db, os.Stdout, *check)
	})
}

// 也可以在升级前执行。只读取账号数量和渠道标识，不加载密文、不打印接收地址。
func inspectOTPChannels(db *gorm.DB, out io.Writer, check bool) error {
	var counts struct{ Email, SMS int64 }
	if err := db.Raw(`SELECT count(CASE WHEN email_otp_enabled THEN 1 END) AS email,
     count(CASE WHEN sms_otp_enabled THEN 1 END) AS sms
     FROM users WHERE disabled = 0`).Scan(&counts).Error; err != nil {
		return fmt.Errorf("查询验证码账号数量失败: %w", err)
	}
	columns := "id,name,type,enabled"
	if db.Migrator().HasColumn(&model.Notification{}, "login_otp") {
		columns += ",login_otp"
	}
	var rows []model.Notification
	if err := db.Select(columns).Where("type IN ?", []string{"email", "webhook"}).Order("id ASC").Find(&rows).Error; err != nil {
		return fmt.Errorf("获取可选渠道失败: %w", err)
	}
	if _, err := fmt.Fprintf(out, "启用账号中使用邮件验证码 %d 个，使用短信验证码 %d 个。\n", counts.Email, counts.SMS); err != nil {
		return err
	}
	ready := make(map[string]bool)
	for _, row := range rows {
		if row.LoginOTP && row.Enabled {
			ready[row.Type] = true
		}
		if _, err := fmt.Fprintf(out, "#%d %s %q enabled=%t loginOtp=%t\n", row.ID, row.Type, row.Name, row.Enabled, row.LoginOTP); err != nil {
			return err
		}
	}
	if (counts.Email > 0 && !ready["email"]) || (counts.SMS > 0 && !ready["webhook"]) {
		const warning = "存在未指定投递渠道的登录方式。请在升级前确认备用登录方式，升级后指定渠道。"
		if check {
			return errors.New(warning)
		}
		if _, err := fmt.Fprintln(out, warning); err != nil {
			return err
		}
	}
	return nil
}
