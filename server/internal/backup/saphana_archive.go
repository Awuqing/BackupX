package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
)

// 限定为本执行器生成的前缀。增量和差异备份在卷号前还包含两个备份 ID。
var hanaPartPattern = regexp.MustCompile(`^(hana_([\pL\p{Nd}_]+)_[0-9]{8}_[0-9]{6})_(databackup|logbackup)_(?:(incremental|differential)_([0-9]+_[0-9]+)_)?[0-9]+_[0-9]+$`)

type hanaArchive struct {
	prefix string
	tenant string
	kind   string
	ids    string
}

func (a *hanaArchive) add(name string) error {
	parts := hanaPartPattern.FindStringSubmatch(filepath.Base(name))
	if parts == nil {
		return fmt.Errorf("无法识别 SAP HANA 备份卷 %q", name)
	}
	kind := parts[4]
	if parts[3] == "logbackup" {
		kind = "log"
	} else if kind == "" {
		kind = "full"
	}
	item := hanaArchive{prefix: filepath.Join(filepath.Dir(name), parts[1]), tenant: parts[2], kind: kind, ids: parts[5]}
	if a.prefix != "" && *a != item {
		return errors.New("SAP HANA 归档包含不同前缀、目录或备份类型，请手动核对备份集")
	}
	*a = item
	return nil
}

func findBackupPrefix(ctx context.Context, dir, tenant string) (string, error) {
	var archive hanaArchive
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("SAP HANA 备份卷类型无效")
		}
		return archive.add(path)
	})
	if err != nil {
		return "", err
	}
	if archive.kind != "full" {
		return "", errors.New("仅完整数据备份支持直接恢复，请使用 SAP HANA 工具恢复增量、差异和日志备份链")
	}
	if !strings.EqualFold(archive.tenant, tenant) {
		return "", errors.New("SAP HANA 归档与目标数据库不匹配，请核对租户库名")
	}
	return archive.prefix, nil
}
