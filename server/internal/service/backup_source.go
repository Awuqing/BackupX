package service

import (
	"encoding/json"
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
