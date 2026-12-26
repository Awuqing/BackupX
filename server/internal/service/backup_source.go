package service

import (
	"encoding/json"
	"path"
	"slices"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
)

// BackupSource 只保存辨识归档所需的来源信息。不能序列化整个任务或未经筛选的扩展配置。
type BackupSource struct {
	Type        string   `json:"type"`
	DBName      string   `json:"dbName,omitempty"`
	DBPath      string   `json:"dbPath,omitempty"`
	SourcePaths []string `json:"sourcePaths,omitempty"`
	HANAKind    string   `json:"hanaKind,omitempty"`
}

func fileSources(task *model.BackupTask) ([]string, error) {
	paths, err := decodeSourcePaths(task.SourcePaths)
	if err != nil {
		return nil, apperror.Internal("BACKUP_TASK_DECODE_FAILED", "无法解析源路径配置", err)
	}
	if len(paths) == 0 && strings.TrimSpace(task.SourcePath) != "" {
		paths = []string{task.SourcePath}
	}
	return paths, nil
}

func captureBackupSource(task *model.BackupTask) (string, error) {
	source := BackupSource{Type: normalizeBackupTaskType(task.Type)}
	switch source.Type {
	case model.BackupTaskTypeFile:
		paths, err := fileSources(task)
		if err != nil {
			return "", err
		}
		source.SourcePaths = paths
	case model.BackupTaskTypeSQLite:
		source.DBPath = strings.TrimSpace(task.DBPath)
	default:
		source.DBName = strings.TrimSpace(task.DBName)
		if source.Type == model.BackupTaskTypeSAPHANA {
			options, err := backup.ValidateSAPHANAOptions(backup.DatabaseSpec{ExtraConfig: task.ExtraConfig})
			if err != nil {
				return "", apperror.BadRequest("BACKUP_TASK_HANA_INVALID", err.Error(), err)
			}
			source.HANAKind = options.BackupLevel
			if options.BackupType == "log" {
				source.HANAKind = "log"
			}
		}
	}
	data, err := json.Marshal(source)
	if err != nil {
		return "", apperror.Internal("BACKUP_SOURCE_ENCODE_FAILED", "无法记录备份来源", err)
	}
	return string(data), nil
}

// 只有空列代表旧版记录。已有内容但无法解析时不能回退到当前任务配置。
func readBackupSource(record *model.BackupRecord) (*BackupSource, error) {
	if record.SourceSnapshot == "" {
		return nil, nil
	}
	var source BackupSource
	if err := json.Unmarshal([]byte(record.SourceSnapshot), &source); err != nil || source.Type == "" {
		return nil, apperror.Conflict("BACKUP_SOURCE_INVALID", "备份来源记录不完整，请先核对归档", err)
	}
	return &source, nil
}

// 仅来源记录完整且目录顺序一致时才能断言两个快照来自同一组文件。
func sameFileSource(a, b *BackupSource) bool {
	return a != nil && b != nil && a.Type == model.BackupTaskTypeFile && b.Type == a.Type &&
		len(a.SourcePaths) != 0 && slices.Equal(a.SourcePaths, b.SourcePaths)
}

// 旧记录仅在对象路径完整符合 BackupX 生成规则时取其类型，不能从当前任务推断原库名。
func recordedType(record *model.BackupRecord, source *BackupSource) string {
	if source != nil {
		return source.Type
	}
	switch record.BackupKind {
	case model.BackupKindDifferential, model.BackupKindRepository:
		return model.BackupTaskTypeFile
	case model.BackupKindBinlog:
		return model.BackupTaskTypeMySQL
	}
	if record.FileName == "" || path.Base(record.FileName) != record.FileName {
		return ""
	}
	parts := strings.SplitN(record.StoragePath, "/", 3)
	if len(parts) != 3 || parts[0] != "BackupX" {
		return ""
	}
	kind := normalizeBackupTaskType(parts[1])
	switch kind {
	case "file", "sqlite", "mysql", "postgresql", "mongodb", "sqlserver", "saphana":
		if record.StoragePath == backup.BuildStorageKey(parts[1], record.StartedAt, record.FileName) ||
			record.StoragePath == backup.BuildRecordStorageKey(parts[1], record.StartedAt, record.ID, record.FileName) {
			return kind
		}
	}
	return ""
}

func databaseScope(kind, value string) string {
	if kind != model.BackupTaskTypeMySQL && kind != model.BackupTaskTypePostgreSQL {
		return strings.TrimSpace(value)
	}
	var names []string
	for _, part := range strings.Split(value, ",") {
		if name := strings.TrimSpace(part); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ",")
}

func checkRestoreSource(record *model.BackupRecord, task *model.BackupTask, alternate bool) error {
	source, err := readBackupSource(record)
	if err != nil {
		return err
	}
	kind := normalizeBackupTaskType(task.Type)
	if original := recordedType(record, source); original != "" && original != kind {
		return apperror.Conflict("RESTORE_TYPE_CHANGED", "归档类型与当前任务不一致，请先核对备份来源", nil)
	}
	if source == nil {
		return nil
	}
	switch kind {
	case model.BackupTaskTypeFile:
		if alternate {
			return nil
		}
		current, err := fileSources(task)
		if err != nil {
			return err
		}
		if len(current) > 0 && slices.Equal(current, source.SourcePaths) {
			return nil
		}
	case model.BackupTaskTypeSQLite:
		if alternate || source.DBPath != "" && source.DBPath == strings.TrimSpace(task.DBPath) {
			return nil
		}
	default:
		if source.DBName == "" || databaseScope(kind, source.DBName) != databaseScope(kind, task.DBName) {
			return apperror.Conflict("RESTORE_DATABASE_CHANGED", "原始库名与当前任务不一致，请先核对库名和目标实例", nil)
		}
		if kind == model.BackupTaskTypeSAPHANA && source.HANAKind != "full" {
			return apperror.Conflict("RESTORE_HANA_FULL_REQUIRED", "只能直接恢复 SAP HANA 完整数据备份，请用数据库工具恢复日志或增量链", nil)
		}
		return nil
	}
	return apperror.Conflict("RESTORE_PATH_CHANGED", "任务源路径已改变，请核对原路径或指定新的本机恢复位置", nil)
}
