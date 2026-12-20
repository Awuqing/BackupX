package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"backupx/server/internal/config"
	"backupx/server/internal/repository"
	"gorm.io/gorm"
)

func runArchiveConflicts(args []string) error {
	fs := flag.NewFlagSet("archive-conflicts", flag.ExitOnError)
	path := fs.String("config", "", "配置文件路径")
	check := fs.Bool("check", false, "发现共用归档路径时返回非零状态")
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
		return inspectArchiveConflicts(db, os.Stdout, *check)
	})
}

// 兼容 v2.6.0 控制面。只读数据库中的归属，不连接存储，不输出对象路径。
func inspectArchiveConflicts(db *gorm.DB, out io.Writer, check bool) error {
	conflicts, err := repository.NewBackupRecordRepository(db).ArchiveConflicts(context.Background())
	if err != nil {
		return fmt.Errorf("核对归档路径失败: %w", err)
	}
	if len(conflicts) == 0 {
		_, err := fmt.Fprintln(out, "未发现不同归档共用同一存储目标和路径。")
		return err
	}
	for _, item := range conflicts {
		kind := "直写"
		if item.Replica {
			kind = "副本"
		}
		if _, err := fmt.Fprintf(out, "存储目标 #%d · 备份 #%d（%s）与备份 #%d 共用路径\n", item.TargetID, item.RecordID, kind, item.OtherID); err != nil {
			return err
		}
	}
	const warning = "请保留相关记录和对象，核对存储历史版本、独立副本及校验和。"
	if check {
		return errors.New(warning)
	}
	_, err = fmt.Fprintln(out, warning)
	return err
}
