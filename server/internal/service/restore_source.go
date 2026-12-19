package service

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

type restoreCopyReader interface {
	LatestForRestore(context.Context, []uint) ([]model.ReplicationRecord, error)
}

// RestoreSource 是同一目标对整条恢复链的覆盖情况。不会把存储路径、配置或凭据交给客户端。
type RestoreSource struct {
	TargetID   uint   `json:"targetId"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Enabled    bool   `json:"enabled"`
	Matched    int    `json:"matched"`
	Required   int    `json:"required"`
	Selectable bool   `json:"selectable"`
}

// ListSources 只核对历史记录，不访问或修改任何存储对象。
func (s *RestoreService) ListSources(ctx context.Context, backupID uint) ([]RestoreSource, error) {
	record, err := s.restoreRecord(ctx, backupID)
	if err != nil {
		return nil, err
	}
	node, err := resolveRemoteExecutionNode(ctx, s.nodeRepo, record.NodeID)
	if err != nil {
		return nil, err
	}
	if node != nil || (record.NodeID != 0 && s.nodeRepo == nil) || record.BackupKind == model.BackupKindRepository {
		return []RestoreSource{}, nil
	}
	chain, err := s.buildRestoreChain(ctx, record)
	if err != nil {
		return nil, apperror.BadRequest("RESTORE_CHAIN_INVALID", err.Error(), err)
	}
	return s.restoreSources(ctx, chain)
}

func (s *RestoreService) selectSource(ctx context.Context, chain []model.BackupRecord, targetID uint) (RestoreSource, error) {
	options, err := s.restoreSources(ctx, chain)
	if err != nil {
		return RestoreSource{}, err
	}
	for _, option := range options {
		if option.TargetID == targetID && option.Selectable {
			return option, nil
		}
	}
	return RestoreSource{}, apperror.Conflict("RESTORE_COPY_UNAVAILABLE", "指定存储已停用、缺少可核验的归档或副本已变更，请重新选择恢复来源", nil)
}

// 每个归档按目标去重。同一个目标即使重复复制，也不能补足缺失的基线。
func restoreCoverage(chain []model.BackupRecord, replicas []model.ReplicationRecord) (map[uint]int, error) {
	coverage := make(map[uint]int)
	for _, part := range chain {
		if part.BackupKind == model.BackupKindRepository || part.Status != model.BackupRecordStatusSuccess ||
			part.StorageTargetID == 0 || part.FileSize <= 0 || !fs.ValidPath(part.StoragePath) || part.StoragePath == "." ||
			strings.ContainsAny(part.StoragePath, "\\\x00") || len(part.Checksum) != 64 {
			return nil, nil
		}
		if _, err := hex.DecodeString(part.Checksum); err != nil {
			return nil, nil
		}
		matched := map[uint]bool{part.StorageTargetID: true}
		if strings.TrimSpace(part.StorageUploadResults) != "" {
			var uploads []StorageUploadResultItem
			if err := json.Unmarshal([]byte(part.StorageUploadResults), &uploads); err != nil {
				return nil, apperror.Internal("RESTORE_UPLOADS_INVALID", "无法读取备份写入记录", err)
			}
			for _, upload := range uploads {
				if upload.Status == model.BackupRecordStatusSuccess && upload.StorageTargetID != 0 &&
					upload.StoragePath == part.StoragePath && upload.FileSize == part.FileSize {
					matched[upload.StorageTargetID] = true
				}
			}
		}
		for _, replica := range replicas {
			if replica.BackupRecordID == part.ID && replica.TaskID == part.TaskID && replica.SourceTargetID == part.StorageTargetID &&
				replica.Status == model.ReplicationStatusSuccess && replica.DestTargetID != 0 && replica.StoragePath == part.StoragePath &&
				replica.FileSize == part.FileSize && strings.EqualFold(replica.Checksum, part.Checksum) {
				matched[replica.DestTargetID] = true
			}
		}
		for id := range matched {
			coverage[id]++
		}
	}
	// 原始路径始终由默认恢复流程处理。各归档原目标不同时，允许选用覆盖整条链的任一目标。
	if len(chain) > 0 {
		original := chain[0].StorageTargetID
		for _, part := range chain[1:] {
			if part.StorageTargetID != original {
				return coverage, nil
			}
		}
		delete(coverage, original)
	}
	return coverage, nil
}

func (s *RestoreService) restoreSources(ctx context.Context, chain []model.BackupRecord) ([]RestoreSource, error) {
	options := make([]RestoreSource, 0)
	ids := make([]uint, 0, len(chain))
	for _, item := range chain {
		ids = append(ids, item.ID)
	}
	replicas, err := s.copies.LatestForRestore(ctx, ids)
	if err != nil {
		return nil, apperror.Internal("RESTORE_COPIES_FAILED", "无法获取归档副本", err)
	}
	coverage, err := restoreCoverage(chain, replicas)
	if err != nil {
		return nil, err
	}
	if len(coverage) == 0 {
		return options, nil
	}
	targets, err := s.targets.List(ctx)
	if err != nil {
		return nil, apperror.Internal("RESTORE_TARGETS_FAILED", "无法获取恢复来源", err)
	}
	for _, target := range targets {
		if matched := coverage[target.ID]; matched > 0 {
			options = append(options, RestoreSource{
				TargetID: target.ID, Name: target.Name, Type: target.Type, Enabled: target.Enabled,
				Matched: matched, Required: len(chain), Selectable: target.Enabled && matched == len(chain),
			})
		}
	}
	return options, nil
}
