package backup

import (
	"context"
	"errors"
	"fmt"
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

func (r *SQLiteRunner) Restore(ctx context.Context, task TaskSpec, artifactPath string, writer LogWriter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(task.Database.Path) == "" {
		return fmt.Errorf("sqlite database path is required")
	}
	dbPath, err := filepath.Abs(strings.TrimSpace(task.Database.Path))
	if err != nil {
		return err
	}
	if task.RestoreTargetPath != "" {
		if err := ValidateNewSQLitePath(dbPath, task.RestoreTargetPath); err != nil {
			return err
		}
		dbPath = task.RestoreTargetPath
	}
	source, err := os.Stat(artifactPath)
	if err != nil {
		return fmt.Errorf("stat sqlite artifact: %w", err)
	}
	if !source.Mode().IsRegular() {
		return fmt.Errorf("expected a SQLite database file")
	}
	target, err := os.Stat(dbPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat SQLite destination: %w", err)
	}
	if target != nil && (!target.Mode().IsRegular() || os.SameFile(source, target)) {
		return fmt.Errorf("invalid SQLite restore destination")
	}
	if target != nil && task.RestoreTargetPath != "" {
		return fmt.Errorf("SQLite restore destination already exists")
	}
	if _, err := VerifySQLiteIntegrity(ctx, artifactPath); err != nil {
		return fmt.Errorf("validate SQLite before restore: %w", err)
	}
	if target != nil {
		// 由 SQLite 对原库加锁并管理 WAL，禁止直接截断文件或删除关联日志。
		if err := sqliteSnapshot(ctx, artifactPath, dbPath); err != nil {
			return err
		}
	} else if err := restoreNewSQLite(ctx, artifactPath, dbPath); err != nil {
		return err
	}
	writer.WriteLine("SQLite 数据库已恢复")
	return nil
}

// ValidateNewSQLitePath 校验本机并排恢复的独立文件路径。最终发布仍通过 Link 防止竞争覆盖。
func ValidateNewSQLitePath(original, destination string) error {
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination || strings.ContainsRune(destination, 0) {
		return fmt.Errorf("expected an absolute SQLite filename")
	}
	origin, err := filepath.Abs(strings.TrimSpace(original))
	if err != nil {
		return err
	}
	for _, suffix := range []string{"", "-shm", "-wal", "-journal"} {
		if destination == origin+suffix {
			return fmt.Errorf("SQLite destination conflicts with the original database")
		}
		// 不占用其他数据库的日志文件名，包含通过不同目录别名指回原库的情况。
		if suffix != "" && strings.HasSuffix(strings.ToLower(destination), suffix) {
			base := destination[:len(destination)-len(suffix)]
			if info, err := os.Stat(base); err == nil {
				if info.Mode().IsRegular() {
					return fmt.Errorf("SQLite destination is reserved for an existing database")
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return checkVacantSQLitePath(destination)
}

// 提交恢复请求前检查一次，发布前再次检查，避免新库沿用残留的日志或共享内存。
func checkVacantSQLitePath(destination string) error {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(destination + suffix); err == nil {
			if suffix == "" {
				return fmt.Errorf("SQLite restore destination already exists")
			}
			return fmt.Errorf("SQLite destination has an existing %s file", suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// 新库先在同一目录写完并关闭，再以不覆盖已有文件的方式发布。
func restoreNewSQLite(ctx context.Context, source, destination string) (err error) {
	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".backupx-sqlite-*")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.Remove(tmp.Name())) }()
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := sqliteSnapshot(ctx, source, tmp.Name()); err != nil {
		return err
	}
	if err := checkVacantSQLitePath(destination); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Link(tmp.Name(), destination)
}
