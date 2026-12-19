package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"backupx/server/internal/security"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func readResetPassword(input io.Reader, password string, fromStdin bool) (string, error) {
	if fromStdin == (password != "") {
		return "", errors.New("请从 --password-stdin 和 --password 中选择一种")
	}
	if fromStdin {
		// 多读 CRLF 和一个溢出字节，避免截断后误用密码前缀。
		data, err := io.ReadAll(io.LimitReader(input, security.MaxLoginPasswordBytes+3))
		if err != nil {
			return "", fmt.Errorf("读取标准输入失败: %w", err)
		}
		password = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
		if strings.ContainsAny(password, "\r\n") {
			return "", errors.New("标准输入只允许一行密码")
		}
	}
	if err := security.ValidateNewPassword(password); err != nil {
		return "", err
	}
	return password, nil
}

// runResetPassword 通过 CLI 直接操作 SQLite 重置用户密码，无需完整 app 初始化。
func runResetPassword(args []string) {
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	username := fs.String("username", "admin", "要重置密码的用户名")
	password := fs.String("password", "", "新密码（建议改用 --password-stdin）")
	fromStdin := fs.Bool("password-stdin", false, "从标准输入读取一行新密码")
	configPath := fs.String("config", "", "配置文件路径")
	if err := fs.Parse(args); err != nil {
		os.Exit(1)
	}

	value, err := readResetPassword(os.Stdin, *password, *fromStdin)
	if err != nil || fs.NArg() != 0 {
		if err != nil {
			fmt.Fprintf(os.Stderr, "密码输入错误：%v\n", err)
		}
		fs.Usage()
		os.Exit(1)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载配置失败：%v\n", err)
		os.Exit(1)
	}

	if err := resetExistingDatabase(cfg.Database.Path, *username, value); err != nil {
		fmt.Fprintf(os.Stderr, "密码更新失败：%v\n", err)
		os.Exit(1)
	}
	fmt.Printf("用户 %q 密码已重置，原登录会话和可信设备授权已失效\n", *username)
}

// 恢复命令不初始化数据库。路径有误时直接失败，避免在当前目录留下一个空库。
func resetExistingDatabase(path, username, password string) (err error) {
	var uri *url.URL
	if strings.HasPrefix(path, "file:") {
		uri, err = url.Parse(path)
		if err != nil {
			return fmt.Errorf("配置中的数据库 URI 无效: %w", err)
		}
	} else {
		filename, query, _ := strings.Cut(path, "?")
		absolute, err := filepath.Abs(filename)
		if err != nil {
			return err
		}
		uri = &url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: query}
	}
	options, err := url.ParseQuery(uri.RawQuery)
	if err != nil {
		return err
	}
	if mode := options.Get("mode"); mode != "" && mode != "rw" && mode != "rwc" {
		return errors.New("重置密码需要可写的现有数据库")
	}
	options.Set("mode", "rw")
	uri.RawQuery = options.Encode()
	db, err := gorm.Open(sqlite.Open(uri.String()), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		return fmt.Errorf("打开已有数据库失败: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sqlDB.Close()) }()
	return resetAccountPassword(db, username, password)
}

func resetAccountPassword(db *gorm.DB, username, password string) error {
	hash, err := security.HashPassword(password)
	if err != nil {
		return fmt.Errorf("处理新密码失败: %w", err)
	}
	// 密码和会话版本必须同时写入。更新时保留已绑定的 MFA、角色及账号启用状态。
	result := db.Model(&model.User{}).Where("username = ?", username).Updates(map[string]any{
		"password_hash":                 hash,
		"session_version":               gorm.Expr("session_version + 1"),
		"trusted_devices":               "",
		"out_of_band_otp_ciphertext":    "",
		"webauthn_challenge_ciphertext": "",
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("找不到用户 %q", username)
	}
	return nil
}
