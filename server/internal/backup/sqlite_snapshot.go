package backup

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"modernc.org/libc"
	sqlite3 "modernc.org/sqlite/lib"
)

// 当前 GORM 驱动未暴露 online backup。使用同一套纯 Go SQLite 底层接口，
// 不注册第二个 database/sql 驱动，不依赖系统 sqlite3 命令。
func openSnapshotDB(tls *libc.TLS, path string, flags int32) (uintptr, error) {
	if strings.IndexByte(path, 0) >= 0 {
		return 0, fmt.Errorf("invalid SQLite path")
	}
	name, err := libc.CString(path)
	if err != nil {
		return 0, err
	}
	defer libc.Xfree(tls, name)
	const ptrBytes = strconv.IntSize / 8
	out := tls.Alloc(ptrBytes)
	defer tls.Free(ptrBytes)
	libc.AtomicStorePUintptr(out, 0)
	code := sqlite3.Xsqlite3_open_v2(tls, name, out, flags|sqlite3.SQLITE_OPEN_PRIVATECACHE, 0)
	db := libc.AtomicLoadPUintptr(out)
	if code != sqlite3.SQLITE_OK {
		openErr := snapshotError(tls, "open", code)
		if db != 0 {
			openErr = errors.Join(openErr, closeSnapshotDB(tls, db))
		}
		return 0, openErr
	}
	return db, nil
}

func snapshotError(tls *libc.TLS, operation string, code int32) error {
	return fmt.Errorf("SQLite %s (%d): %s", operation, code, libc.GoString(sqlite3.Xsqlite3_errstr(tls, code)))
}

func closeSnapshotDB(tls *libc.TLS, db uintptr) error {
	if code := sqlite3.Xsqlite3_close_v2(tls, db); code != sqlite3.SQLITE_OK {
		return snapshotError(tls, "close", code)
	}
	return nil
}

// 分页读取已提交的数据库视图，包括尚未写回主文件的 WAL 页。取消或失败后由
// backup_finish 回滚未完成的目标事务，再依次关闭两个连接及其线程局部资源。
func sqliteSnapshot(ctx context.Context, source, destination string) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	tls := libc.NewTLS()
	defer tls.Close()
	src, err := openSnapshotDB(tls, source, sqlite3.SQLITE_OPEN_READONLY)
	if err != nil {
		return fmt.Errorf("source: %w", err)
	}
	defer func() { err = errors.Join(err, closeSnapshotDB(tls, src)) }()
	dst, err := openSnapshotDB(tls, destination, sqlite3.SQLITE_OPEN_READWRITE|sqlite3.SQLITE_OPEN_CREATE)
	if err != nil {
		return fmt.Errorf("destination: %w", err)
	}
	defer func() { err = errors.Join(err, closeSnapshotDB(tls, dst)) }()
	schema, err := libc.CString("main")
	if err != nil {
		return err
	}
	defer libc.Xfree(tls, schema)
	handle := sqlite3.Xsqlite3_backup_init(tls, dst, schema, src, schema)
	if handle == 0 {
		return snapshotError(tls, "backup init", sqlite3.Xsqlite3_errcode(tls, dst))
	}
	defer func() {
		if code := sqlite3.Xsqlite3_backup_finish(tls, handle); code != sqlite3.SQLITE_OK && err == nil {
			err = snapshotError(tls, "backup finish", code)
		}
	}()
	var busySince time.Time
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		code := sqlite3.Xsqlite3_backup_step(tls, handle, 256)
		switch code {
		case sqlite3.SQLITE_DONE:
			return nil
		case sqlite3.SQLITE_OK:
			busySince = time.Time{}
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			if busySince.IsZero() {
				busySince = time.Now()
			}
			if time.Since(busySince) >= 5*time.Second {
				return snapshotError(tls, "backup lock", code)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		default:
			return snapshotError(tls, "backup step", code)
		}
	}
}
