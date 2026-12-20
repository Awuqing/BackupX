package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var fileNameCleaner = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)

func EnsureTempRoot() (string, error) {
	root := filepath.Join(os.TempDir(), "backupx")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("create backup temp root: %w", err)
	}
	return root, nil
}

func CreateTaskTempDir(taskName string, startedAt time.Time) (string, error) {
	root, err := EnsureTempRoot()
	if err != nil {
		return "", err
	}
	name := sanitizeTaskName(taskName)
	if name == "" {
		name = "backup"
	}
	prefix := fmt.Sprintf("%s_%s-", name, startedAt.UTC().Format("20060102_150405"))
	path, err := os.MkdirTemp(root, prefix)
	if err != nil {
		return "", fmt.Errorf("create task temp dir: %w", err)
	}
	return path, nil
}

func createDumpDir(task TaskSpec, startedAt time.Time) (string, error) {
	if task.TempDir == "" {
		return CreateTaskTempDir(task.Name, startedAt)
	}
	if err := os.MkdirAll(task.TempDir, 0o700); err != nil {
		return "", fmt.Errorf("create dump root: %w", err)
	}
	return os.MkdirTemp(task.TempDir, "backupx-dump-*")
}

// 导出失败时调用方拿不到 RunResult，需在 runner 中回收本次私有目录。
func finishDump(file *os.File, dir string, result **RunResult, err *error) {
	if file != nil {
		if closeErr := file.Close(); closeErr != nil {
			*err = errors.Join(*err, closeErr)
		}
	}
	if *err != nil {
		*result = nil
		*err = errors.Join(*err, os.RemoveAll(dir))
	}
}

func BuildArtifactName(taskName string, startedAt time.Time, extension string) string {
	name := sanitizeTaskName(taskName)
	if name == "" {
		name = "backup"
	}
	ext := strings.TrimSpace(extension)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return fmt.Sprintf("%s_%s%s", name, startedAt.UTC().Format("20060102_150405"), ext)
}

func BuildStorageKey(backupType string, startedAt time.Time, fileName string) string {
	typeName := strings.TrimSpace(strings.ToLower(backupType))
	if typeName == "" {
		typeName = "file"
	}
	return filepath.ToSlash(filepath.Join("BackupX", typeName, startedAt.UTC().Format("060102"), fileName))
}

// BuildRecordStorageKey isolates artifacts even when two jobs produce the same filename.
// The Master validates this namespace before accepting a relayed upload, so one
// Agent cannot overwrite another record's object on centrally mounted storage.
func BuildRecordStorageKey(backupType string, startedAt time.Time, recordID uint, fileName string) string {
	typeName := strings.TrimSpace(strings.ToLower(backupType))
	if typeName == "" {
		typeName = "file"
	}
	return filepath.ToSlash(filepath.Join("BackupX", typeName, startedAt.UTC().Format("060102"), "records", fmt.Sprintf("%d", recordID), fileName))
}

func sanitizeTaskName(value string) string {
	trimmed := strings.TrimSpace(strings.ToLower(value))
	trimmed = strings.ReplaceAll(trimmed, " ", "-")
	trimmed = fileNameCleaner.ReplaceAllString(trimmed, "-")
	trimmed = strings.Trim(trimmed, "-._")
	return trimmed
}
