package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	"backupx/server/internal/backup"
	"github.com/glebarez/sqlite"
)

// 只读打开已下载、校验、解包完毕的独立文件。先检查文件头，避免将空文件作为新数据库。
func verifySQLiteCopy(ctx context.Context, artifact string) (report *backup.VerifyReport, err error) {
	report, err = backup.VerifySQLiteFile(artifact)
	if err != nil {
		return report, err
	}
	path, err := filepath.Abs(artifact)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open(sqlite.DriverName, uri.String())
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&result); err != nil {
		return nil, fmt.Errorf("SQLite 完整性检查失败：%w", err)
	}
	if result != "ok" {
		return nil, fmt.Errorf("SQLite 完整性检查未通过：%s", result)
	}
	report.Detail = fmt.Sprintf("SQLite 完整性检查通过（只读副本，%d bytes）", report.FileBytes)
	return report, nil
}
