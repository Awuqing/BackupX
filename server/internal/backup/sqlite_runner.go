package backup

import (
	"context"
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

func (r *SQLiteRunner) Restore(_ context.Context, task TaskSpec, artifactPath string, writer LogWriter) error {
	dbPath := filepath.Clean(strings.TrimSpace(task.Database.Path))
	if dbPath == "" {
		return fmt.Errorf("sqlite database path is required")
	}
	if err := copyFile(artifactPath, dbPath); err != nil {
		return err
	}
	writer.WriteLine("SQLite 数据库已恢复")
	return nil
}

func copyFile(sourcePath string, targetPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("open source file: %w", err)
	}
	defer source.Close()
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return fmt.Errorf("create target directory: %w", err)
	}
	target, err := os.Create(targetPath)
	if err != nil {
		return fmt.Errorf("create target file: %w", err)
	}
	defer target.Close()
	if _, err := io.Copy(target, source); err != nil {
		return fmt.Errorf("copy file content: %w", err)
	}
	return nil
}
