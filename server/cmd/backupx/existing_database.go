package main

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 维护命令不初始化数据库。路径有误时直接失败，避免在当前目录留下一个空库。
func withExistingDatabase(path string, writable bool, run func(*gorm.DB) error) (err error) {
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
	if mode := options.Get("mode"); mode != "" && mode != "rw" && mode != "rwc" && (writable || mode != "ro") {
		return errors.New("配置的数据库模式不支持当前操作")
	}
	if writable {
		options.Set("mode", "rw")
	} else {
		options.Set("mode", "ro")
	}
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
	return run(db)
}
