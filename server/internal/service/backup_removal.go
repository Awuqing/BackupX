package service

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
)

type removalObject struct {
	model.BackupObject
	provider storage.StorageProvider
	command  map[string]any
	version  string
}

type recordRemoval struct {
	record     *model.BackupRecord
	repository bool
	objects    []removalObject
}

func resumingRemoval(record *model.BackupRecord) bool {
	return record.Status == model.BackupRecordStatusDeleting && record.RetentionPlan != ""
}

// 整个删除批次共用一次归属检查。在第一次访问存储或发送远程命令前拒绝冲突。
func (s *BackupExecutionService) checkArchiveRemoval(ctx context.Context, records []model.BackupRecord) error {
	if len(records) == 0 {
		return nil
	}
	shared, err := s.records.SharedArchiveTargets(ctx)
	if err != nil {
		return apperror.Internal("BACKUP_OBJECT_CHECK_FAILED", "无法核对归档路径，已停止删除", err)
	}
	for _, record := range records {
		if target := shared[record.ID]; target != 0 {
			return apperror.Conflict("BACKUP_OBJECT_SHARED", fmt.Sprintf("备份 #%d 在存储目标 #%d 的路径还有其他记录或副本使用，已停止删除", record.ID, target), nil)
		}
	}
	return nil
}

// prepareRecordRemoval 在删除第一份数据前确认所有存储位置。Agent 直写磁盘只分派到原节点。
func (s *BackupExecutionService) prepareRecordRemoval(ctx context.Context, record *model.BackupRecord, providers map[uint]storage.StorageProvider) (*recordRemoval, error) {
	objects, err := record.StoredObjects()
	if err != nil {
		return nil, apperror.Conflict("BACKUP_RECORD_OBJECTS_INVALID", fmt.Sprintf("备份 #%d 的存储信息不完整，已停止删除", record.ID), err)
	}
	return s.prepareObjectRemoval(ctx, record, objects, providers)
}

func (s *BackupExecutionService) prepareObjectRemoval(ctx context.Context, record *model.BackupRecord, objects []model.BackupObject, providers map[uint]storage.StorageProvider) (*recordRemoval, error) {
	plan := &recordRemoval{record: record, repository: record.BackupKind == model.BackupKindRepository}
	for _, object := range objects {
		location := *record
		location.StorageTargetID, location.StoragePath = object.StorageTargetID, object.StoragePath
		location.StorageTransferMode = object.TransferMode
		node, target, err := remoteDiskOwner(ctx, s.nodeRepo, s.targets, &location)
		if err != nil {
			return nil, err
		}
		if target == nil {
			target, err = loadStorageTarget(ctx, s.targets, object.StorageTargetID)
			if err != nil {
				return nil, err
			}
		}
		item := removalObject{BackupObject: object, version: repository.RetentionTargetVersion(target)}
		if node != nil {
			if s.agentDispatcher == nil || plan.repository {
				return nil, apperror.BadRequest("BACKUP_RECORD_CROSS_NODE_LOCAL_DISK",
					fmt.Sprintf("无法向节点 %s 下发本地磁盘清理命令，已停止删除", node.Name), nil)
			}
			config := map[string]any{}
			if err := s.cipher.DecryptJSON(target.ConfigCiphertext, &config); err != nil {
				return nil, apperror.Internal("BACKUP_STORAGE_TARGET_DECRYPT_FAILED", "无法解密存储目标配置", err)
			}
			item.command = map[string]any{"targetType": target.Type, "targetConfig": config, "storagePath": object.StoragePath}
		} else {
			provider := providers[object.StorageTargetID]
			if provider == nil {
				provider, err = storageProviderFromTarget(s.transferContext(ctx, 0), s.storageRegistry, s.cipher, target)
				if err != nil {
					return nil, err
				}
				providers[object.StorageTargetID] = provider
			}
			item.provider = provider
		}
		plan.objects = append(plan.objects, item)
	}
	return plan, nil
}

// acquireRepositoryLocks 多目标始终按相同顺序独占，避免清理与写入 CDC 索引互相干扰。
func (s *BackupExecutionService) acquireRepositoryLocks(targetIDs []uint) func() {
	sort.Slice(targetIDs, func(i, j int) bool { return targetIDs[i] < targetIDs[j] })
	unlocks := make([]func(), 0, len(targetIDs))
	for i, targetID := range targetIDs {
		if i == 0 || targetID != targetIDs[i-1] {
			unlocks = append(unlocks, s.acquireRepositoryLock(targetID))
		}
	}
	return func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
}

func (s *BackupExecutionService) removePreparedRecord(ctx context.Context, plan *recordRemoval) error {
	// 手动删除、任务删除和自动清理共享逐副本确认。入队本身不能移除记录。
	for _, item := range plan.objects {
		if item.command != nil {
			return s.queueAgentRetention(ctx, plan.record, plan)
		}
	}
	if plan.record.RetentionPlan != "" || plan.record.Status == model.BackupRecordStatusDeleting {
		return errors.New("原节点的清理命令尚未完成，不能改由 Master 清理")
	}
	if plan.repository {
		ids := make([]uint, 0, len(plan.objects))
		for _, item := range plan.objects {
			ids = append(ids, item.StorageTargetID)
		}
		unlock := s.acquireRepositoryLocks(ids)
		defer unlock()
	}
	for _, item := range plan.objects {
		if err := item.provider.Delete(ctx, item.StoragePath); err != nil {
			return apperror.Internal("BACKUP_RECORD_DELETE_FAILED", fmt.Sprintf("无法清理备份 #%d 在存储目标 #%d 上的文件，记录保留以便重试", plan.record.ID, item.StorageTargetID), err)
		}
	}
	if plan.repository {
		for _, item := range plan.objects {
			if _, err := backup.NewRepositoryStore(s.cipher.Key()).Prune(ctx, item.provider); err != nil {
				return apperror.Internal("BACKUP_REPOSITORY_PRUNE_FAILED", fmt.Sprintf("无法清理存储目标 %d 的 CDC 仓库，记录保留以便重试", item.StorageTargetID), err)
			}
		}
	}
	if err := s.records.Delete(ctx, plan.record.ID); err != nil {
		return apperror.Internal("BACKUP_RECORD_DELETE_FAILED", "无法删除备份记录", err)
	}
	return nil
}
