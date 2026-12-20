package backup

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type SQLiteRunner struct{}

func NewSQLiteRunner() *SQLiteRunner {
	return &SQLiteRunner{}
}

func (r *SQLiteRunner) Type() string {
	return "sqlite"
}

func (r *SQLiteRunner) Run(ctx context.Context, task TaskSpec, writer LogWriter) (*RunResult, error) {
	if strings.TrimSpace(task.Database.Path) == "" {
		return nil, fmt.Errorf("sqlite database path is required")
	}
	dbPath, err := filepath.Abs(strings.TrimSpace(task.Database.Path))
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dbPath)
	if err != nil {
		return nil, fmt.Errorf("stat sqlite database: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("expected a non-empty SQLite database file")
	}
	ext := strings.TrimPrefix(filepath.Ext(dbPath), ".")
	if ext == "" {
		ext = "sqlite"
	}
	tempDir, artifactPath, err := createTempArtifact(task.TempDir, task.Name, ext)
	if err != nil {
		return nil, err
	}
	if err := sqliteSnapshot(ctx, dbPath, artifactPath); err != nil {
		return nil, errors.Join(err, os.RemoveAll(tempDir))
	}
	writer.WriteLine("SQLite 在线快照已完成")
	return &RunResult{ArtifactPath: artifactPath, FileName: filepath.Base(artifactPath), TempDir: tempDir}, nil
}

func (r *SQLiteRunner) Restore(ctx context.Context, task TaskSpec, artifactPath string, writer LogWriter) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(task.Database.Path) == "" {
		return fmt.Errorf("sqlite database path is required")
	}
	original, err := filepath.Abs(strings.TrimSpace(task.Database.Path))
	if err != nil {
		return err
	}
	dest := original
	if task.RestoreTargetPath != "" {
		dest = task.RestoreTargetPath
		if err := ValidateNewSQLitePath(original, dest); err != nil {
			return err
		}
	}
	source, err := os.Stat(artifactPath)
	if err != nil {
		return fmt.Errorf("stat sqlite artifact: %w", err)
	}
	if !source.Mode().IsRegular() {
		return fmt.Errorf("expected a SQLite database file")
	}
	if _, err := VerifySQLiteIntegrity(ctx, artifactPath); err != nil {
		return fmt.Errorf("validate SQLite before restore: %w", err)
	}
	root, err := openRestoreRoot(filepath.Dir(dest), true)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	name := filepath.Base(dest)
	target, err := root.Lstat(name)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := restoreNewSQLite(ctx, artifactPath, source, root, name); err != nil {
			return err
		}
	case err != nil:
		return fmt.Errorf("stat SQLite destination: %w", err)
	case task.RestoreTargetPath != "":
		return fmt.Errorf("SQLite restore destination already exists")
	case !target.Mode().IsRegular() || os.SameFile(source, target):
		return fmt.Errorf("invalid SQLite restore destination")
	default:
		// 仅原库允许原位写入，由 SQLite 加锁并管理 WAL。
		if err := sqliteSnapshot(ctx, artifactPath, original); err != nil {
			return err
		}
	}
	writer.WriteLine("SQLite 数据库已恢复")
	return nil
}

// ValidateNewSQLitePath 在入队前检查目标，不创建目录。实际发布再次检查并以硬链接防止覆盖。
func ValidateNewSQLitePath(original, destination string) (err error) {
	name := filepath.Base(destination)
	if filepath.Clean(destination) != destination || !filepath.IsLocal(name) || name == "." || ValidateRestoreDirectory(destination) != nil {
		return errors.New("expected an absolute SQLite filename")
	}
	origin, err := filepath.Abs(strings.TrimSpace(original))
	if err != nil {
		return err
	}
	for _, suffix := range []string{"", "-shm", "-wal", "-journal"} {
		if destination == origin+suffix {
			return errors.New("SQLite destination conflicts with the original database")
		}
	}
	root, err := openRestoreRoot(filepath.Dir(destination), false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return checkVacantSQLitePath(root, name)
}

func checkVacantSQLitePath(root *os.Root, name string) error {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := root.Lstat(name + suffix); err == nil {
			if suffix == "" {
				return errors.New("SQLite restore destination already exists")
			}
			return fmt.Errorf("SQLite destination has an existing %s file", suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// 不占用其他数据库的日志文件名，包括通过不同目录别名指回原库的情况。
		if suffix != "" && len(name) > len(suffix) && strings.HasSuffix(strings.ToLower(name), suffix) {
			base := name[:len(name)-len(suffix)]
			if _, err := root.Lstat(base); err == nil {
				return errors.New("SQLite destination is reserved for an existing database")
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// 已验证的独立快照无需再让 SQLite 按用户提供的路径打开新库。
// 复制、同步、关闭后再发布，目标和临时文件始终由同一个目录句柄管理。
func restoreNewSQLite(ctx context.Context, source string, info os.FileInfo, root *os.Root, name string) (err error) {
	if err := checkVacantSQLitePath(root, name); err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, input.Close()) }()
	current, err := input.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
		return errors.New("SQLite artifact changed after validation")
	}
	tempName := ".backupx-sqlite-" + rand.Text()
	tmp, err := root.OpenFile(tempName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Remove(tempName)) }()
	n, copyErr := io.Copy(tmp, archiveReader{ctx, input})
	if copyErr == nil && n != info.Size() {
		copyErr = errors.New("SQLite artifact size changed during restore")
	}
	if copyErr == nil {
		copyErr = tmp.Sync()
	}
	if err := errors.Join(copyErr, tmp.Close(), ctx.Err()); err != nil {
		return err
	}
	if err := checkVacantSQLitePath(root, name); err != nil {
		return err
	}
	return root.Link(tempName, name)
}
