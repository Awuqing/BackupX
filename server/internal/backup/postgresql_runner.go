package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type PostgreSQLRunner struct {
	executor CommandExecutor
}

func NewPostgreSQLRunner(executor CommandExecutor) *PostgreSQLRunner {
	if executor == nil {
		executor = NewOSCommandExecutor()
	}
	return &PostgreSQLRunner{executor: executor}
}

func (r *PostgreSQLRunner) Type() string {
	return "postgresql"
}

func (r *PostgreSQLRunner) Run(ctx context.Context, task TaskSpec, writer LogWriter) (result *RunResult, err error) {
	if err := ValidateDatabaseScope(r.Type(), strings.Join(task.Database.Names, ",")); err != nil {
		return nil, err
	}
	if _, err := r.executor.LookPath("pg_dump"); err != nil {
		return nil, fmt.Errorf("未找到 pg_dump 命令 (请确保服务器已安装 postgresql-client)")
	}
	startedAt := task.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	tempDir, err := createDumpDir(task, startedAt)
	if err != nil {
		return nil, err
	}
	fileName := BuildArtifactName(task.Name, startedAt, "sql")
	artifactPath := filepath.Join(tempDir, fileName)
	file, err := os.Create(artifactPath)
	defer finishDump(file, tempDir, &result, &err)
	if err != nil {
		return nil, fmt.Errorf("create postgresql dump file: %w", err)
	}
	dbNames := normalizeDatabaseNames(task.Database.Names)
	if len(dbNames) == 0 {
		return nil, fmt.Errorf("postgresql database names are required")
	}
	writer.WriteLine(fmt.Sprintf("连接到 PostgreSQL: %s:%d", task.Database.Host, task.Database.Port))
	writer.WriteLine(fmt.Sprintf("备份数据库: %s", strings.Join(dbNames, ", ")))
	var size int64
	for index, name := range dbNames {
		args := []string{"--clean", "--if-exists", "--create", "--format=plain", "--no-password", "-h", task.Database.Host, "-p", strconv.Itoa(task.Database.Port), "-U", task.Database.User, "--dbname", name}
		writer.WriteLine(fmt.Sprintf("开始导出数据库 [%d/%d]: %s", index+1, len(dbNames), name))
		stderrWriter := newLogLineWriter(writer, "pg_dump")
		runErr := r.executor.Run(ctx, "pg_dump", args, CommandOptions{Stdout: file, Stderr: stderrWriter, Env: []string{"PGPASSWORD=" + task.Database.Password}})
		stderrWriter.Flush()
		if runErr != nil {
			return nil, fmt.Errorf("run pg_dump for %s: %w", name, runErr)
		}
		info, err := file.Stat()
		if err != nil {
			return nil, fmt.Errorf("stat postgresql dump: %w", err)
		}
		if info.Size() <= size {
			return nil, fmt.Errorf("第 %d 个数据库的 pg_dump 产物为空，请检查权限和连接", index+1)
		}
		size = info.Size()
		writer.WriteLine(fmt.Sprintf("数据库 %s 导出完成", name))
		if index < len(dbNames)-1 {
			if n, err := file.WriteString("\n\n"); err != nil {
				return nil, fmt.Errorf("write dump separator: %w", err)
			} else {
				size += int64(n)
			}
		}
	}
	writer.WriteLine(fmt.Sprintf("PostgreSQL 导出完成（文件大小: %s）", formatFileSize(size)))
	return &RunResult{ArtifactPath: artifactPath, FileName: fileName, TempDir: tempDir, Size: size, StorageKey: BuildStorageKey("postgresql", startedAt, fileName)}, nil
}

func (r *PostgreSQLRunner) Restore(ctx context.Context, task TaskSpec, artifactPath string, writer LogWriter) error {
	if _, err := r.executor.LookPath("psql"); err != nil {
		return fmt.Errorf("未找到 psql 命令 (请确保服务器已安装 postgresql-client)")
	}
	writer.WriteLine("开始执行 psql 恢复")
	// 不加载执行账号的 psqlrc。脚本首个 SQL 错误必须让本次恢复失败。
	args := []string{"-X", "-w", "-v", "ON_ERROR_STOP=1", "-h", task.Database.Host, "-p", strconv.Itoa(task.Database.Port), "-U", task.Database.User, "-d", "postgres", "-f", artifactPath}
	if err := r.executor.Run(ctx, "psql", args, CommandOptions{Env: []string{"PGPASSWORD=" + task.Database.Password}}); err != nil {
		return fmt.Errorf("run psql restore: %w", err)
	}
	writer.WriteLine("PostgreSQL 恢复完成")
	return nil
}
