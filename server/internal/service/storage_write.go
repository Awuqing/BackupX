package service

import (
	"context"
	"fmt"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
)

type backupDestination struct {
	target *model.StorageTarget
	err    error
}

func storageUsageSnapshot(ctx context.Context, records repository.BackupRecordRepository) (map[uint]int64, error) {
	items, err := records.StorageUsage(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage usage snapshot: %w", err)
	}
	usage := make(map[uint]int64, len(items))
	for _, item := range items {
		usage[item.StorageTargetID] = item.TotalSize
	}
	return usage, nil
}

func (s *BackupExecutionService) quotaUsage(ctx context.Context, destinations []backupDestination, logger backup.LogSink) map[uint]int64 {
	for _, dest := range destinations {
		if dest.err != nil || dest.target.QuotaBytes <= 0 {
			continue
		}
		usage, err := storageUsageSnapshot(ctx, s.records)
		if err != nil {
			logger.Warnf("读取存储目标用量失败，仅校验本次写入大小：%v", err)
		}
		return usage
	}
	return nil
}

// 从任务发起时的配置构建写入计划。目标失效时保留其失败原因，其他目标可继续。
// 排队结束和真正写入时都要按同一份配置检查，防止打包期间切换去向。
func (s *BackupExecutionService) planBackupUploads(ctx context.Context, task *model.BackupTask) ([]backupDestination, []StorageUploadResultItem, error) {
	ids := collectTargetIDs(task)
	if len(ids) == 0 {
		return nil, nil, fmt.Errorf("没有关联的存储目标")
	}
	configs := make(map[uint]*model.StorageTarget, len(ids))
	for i := range task.StorageTargets {
		target := &task.StorageTargets[i]
		configs[target.ID] = target
	}
	if task.StorageTarget.ID != 0 {
		configs[task.StorageTarget.ID] = &task.StorageTarget
	}

	plan := make([]backupDestination, 0, len(ids))
	var failures []StorageUploadResultItem
	for _, id := range ids {
		target := configs[id]
		var err error
		if target == nil || target.ConfigCiphertext == "" {
			target, err = loadStorageTarget(ctx, s.targets, id)
			if err == nil {
				err = checkWriteTarget(target)
			}
		} else if err = checkWriteTarget(target); err == nil {
			err = recheckWriteTarget(ctx, s.targets, target)
		}
		if target == nil {
			target = &model.StorageTarget{ID: id, Name: fmt.Sprintf("target-%d", id)}
		}
		plan = append(plan, backupDestination{target: target, err: err})
		if err != nil {
			failures = append(failures, StorageUploadResultItem{StorageTargetID: id, StorageTargetName: target.Name, Status: "failed", Error: err.Error()})
		}
	}
	if len(failures) == len(ids) {
		messages := make([]string, 0, len(failures))
		for _, item := range failures {
			messages = append(messages, item.StorageTargetName+": "+item.Error)
		}
		return nil, failures, fmt.Errorf("没有可写的存储目标：%s", strings.Join(messages, "；"))
	}
	return plan, nil, nil
}

// 配额和历史统计使用相同的记录大小。CDC 计入快照逻辑大小，与去重后新增的块大小无关。
func checkStorageQuota(target *model.StorageTarget, used, size int64) error {
	if target.QuotaBytes > 0 && (used < 0 || size < 0 || size > target.QuotaBytes-used) {
		return apperror.BadRequest("BACKUP_STORAGE_QUOTA_EXCEEDED", fmt.Sprintf("超出存储目标配额（当前 %d，新增 %d，配额 %d）", used, size, target.QuotaBytes), nil)
	}
	return nil
}

func checkTargetQuota(ctx context.Context, records repository.BackupRecordRepository, target *model.StorageTarget, replacingReplica uint, size int64) error {
	if target.QuotaBytes <= 0 {
		return nil
	}
	usage, err := records.TargetStorageUsage(ctx, target.ID, replacingReplica)
	if err != nil {
		return apperror.Internal("BACKUP_STORAGE_USAGE_FAILED", "无法读取存储目标用量", err)
	}
	return checkStorageQuota(target, usage.TotalSize, size)
}

func (s *BackupExecutionService) uploadProvider(ctx context.Context, destination backupDestination, nodeID uint, used, size int64) (storage.StorageProvider, error) {
	if destination.err != nil {
		return nil, destination.err
	}
	if err := recheckWriteTarget(ctx, s.targets, destination.target); err != nil {
		return nil, err
	}
	if err := checkStorageQuota(destination.target, used, size); err != nil {
		return nil, err
	}
	return storageProviderFromTarget(s.transferContext(ctx, nodeID), s.storageRegistry, s.cipher, destination.target)
}
