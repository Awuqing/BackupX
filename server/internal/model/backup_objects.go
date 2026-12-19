package model

import (
	"encoding/json"
	"errors"
	"strings"
)

// BackupObject 只描述备份本身的存储位置。异步复制任务的产物有独立的生命周期。
type BackupObject struct {
	StorageTargetID uint   `json:"storageTargetId"`
	StoragePath     string `json:"storagePath"`
}

// StoredObjects 让手动删除和保留策略按同一份上传结果处理多目标写入。
// 旧记录只有主目标。新记录的上传结果若不完整或矛盾，不能猜测应清理哪些路径。
func (r *BackupRecord) StoredObjects() ([]BackupObject, error) {
	defaultPath := strings.TrimSpace(r.StoragePath)
	if strings.TrimSpace(r.StorageUploadResults) == "" {
		if defaultPath == "" {
			return nil, nil
		}
		return []BackupObject{{StorageTargetID: r.StorageTargetID, StoragePath: defaultPath}}, nil
	}
	var results []struct {
		BackupObject
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(r.StorageUploadResults), &results); err != nil {
		return nil, err
	}
	objects := make([]BackupObject, 0, len(results))
	seen := make(map[uint]string, len(results))
	for _, result := range results {
		if !strings.EqualFold(strings.TrimSpace(result.Status), BackupRecordStatusSuccess) {
			continue
		}
		object := result.BackupObject
		object.StoragePath = strings.TrimSpace(object.StoragePath)
		if object.StoragePath == "" {
			object.StoragePath = defaultPath
		}
		if object.StorageTargetID == 0 || object.StoragePath == "" {
			return nil, errors.New("incomplete backup storage location")
		}
		if prior, exists := seen[object.StorageTargetID]; exists {
			if prior != object.StoragePath {
				return nil, errors.New("conflicting backup storage paths")
			}
			continue
		}
		seen[object.StorageTargetID] = object.StoragePath
		objects = append(objects, object)
	}
	if r.Status == BackupRecordStatusSuccess {
		if len(objects) == 0 || (r.StorageTargetID != 0 && defaultPath != "" && seen[r.StorageTargetID] != defaultPath) {
			return nil, errors.New("successful record missing its primary storage copy")
		}
	}
	return objects, nil
}
