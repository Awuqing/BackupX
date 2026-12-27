package service

import (
	"context"
	"errors"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type FilePointsPage struct {
	Items        []repository.FilePoint `json:"items"`
	NextBeforeID uint                   `json:"nextBeforeId,omitempty"`
}

func (s *BackupRecordService) FilePoints(ctx context.Context, taskID, beforeID uint, limit int) (*FilePointsPage, error) {
	if taskID == 0 || limit < 1 || limit > 100 {
		return nil, apperror.BadRequest("FILE_POINTS_INVALID", "请指定备份任务，每次最多读取 100 个恢复点", nil)
	}
	items, err := s.records.ListFilePoints(ctx, taskID, beforeID, limit+1)
	if err != nil {
		return nil, apperror.Internal("FILE_POINTS_FAILED", "无法读取文件恢复点", err)
	}
	page := &FilePointsPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextBeforeID = items[limit-1].ID
	} else if items == nil {
		page.Items = []repository.FilePoint{}
	}
	return page, nil
}

type BrowseFilesInput struct {
	backup.CatalogQuery
	TaskID    uint `json:"taskId"`
	CompareID uint `json:"compareId"`
}

type FileBrowserPage struct {
	*backup.CatalogPage
	Point       repository.FilePoint  `json:"point"`
	Compare     *repository.FilePoint `json:"compare,omitempty"`
	SourcePaths []string              `json:"sourcePaths,omitempty"`
	NodeLocal   bool                  `json:"nodeLocal"`
}

func filePoint(record *model.BackupRecord) repository.FilePoint {
	return repository.FilePoint{
		ID: record.ID, TaskID: record.TaskID, NodeID: record.NodeID, StartedAt: record.StartedAt, BackupKind: record.BackupKind,
		BaseRecordID: record.BaseRecordID, FileSize: record.FileSize, Locked: record.Locked, HasManifest: strings.TrimSpace(record.Manifest) != "",
	}
}

// 一次浏览或历史请求只保留最近一份全量基线。每份差异仍需独立核对
// 任务、节点和历史来源。避免跨请求持有已被清理的记录或失效的目录。
type fileCatalogReader struct {
	records  repository.FileCatalogRepository
	base     *model.BackupRecord
	manifest backup.Manifest
	catalog  *backup.FileCatalog
}

func (r *fileCatalogReader) findManifest(ctx context.Context, id uint) (*model.BackupRecord, error) {
	if r.base != nil && r.base.ID == id {
		return r.base, nil
	}
	record, err := r.records.FindManifest(ctx, id)
	if err == nil && record != nil && record.BackupKind == model.BackupKindFull {
		r.base, r.manifest, r.catalog = record, backup.Manifest{}, nil
	}
	return record, err
}

// fileOrigin 独立核对 URL 中的恢复点和当前任务。记录消失时不能自动换成同一任务的最新备份。
func (r *fileCatalogReader) fileOrigin(ctx context.Context, taskID, id uint) (*model.BackupRecord, *BackupSource, error) {
	item, err := r.findManifest(ctx, id)
	if err != nil {
		return nil, nil, apperror.Internal("BACKUP_RECORD_GET_FAILED", "无法获取备份记录", err)
	}
	if item == nil || item.TaskID != taskID {
		return nil, nil, apperror.New(404, "FILE_POINT_NOT_FOUND", "当前任务中找不到该恢复点", nil)
	}
	source, err := readBackupSource(item)
	if err != nil {
		return nil, nil, err
	}
	kind := recordedType(item, source)
	if item.Status != model.BackupRecordStatusSuccess || strings.TrimSpace(item.StoragePath) == "" ||
		(kind != "" && kind != model.BackupTaskTypeFile) ||
		(item.BackupKind != model.BackupKindFull && item.BackupKind != model.BackupKindRepository && item.BackupKind != model.BackupKindDifferential) {
		return nil, nil, apperror.New(422, "FILE_POINT_UNAVAILABLE", "请选择成功的文件备份", nil)
	}
	return item, source, nil
}

// exactCatalog 不使用旧差异记录的近似清单。不能凭全量基线推断文件在此时点仍然存在。
func (r *fileCatalogReader) exactCatalog(ctx context.Context, item *model.BackupRecord) (*backup.FileCatalog, error) {
	if strings.TrimSpace(item.Manifest) == "" {
		return nil, apperror.New(422, "FILE_MANIFEST_MISSING", "该恢复点没有精确清单，请选择其他版本或全量基线", nil)
	}
	chain, err := resolveBackupChain(ctx, item, r.findManifest)
	if err != nil {
		return nil, apperror.New(422, "BACKUP_CONTENTS_CHAIN_INVALID", "无法读取差异备份的全量基线", err)
	}
	shared := r.base != nil && r.base.ID == chain[0].ID
	manifest := r.manifest
	if !shared || manifest.Entries == nil {
		manifest, _, err = contentManifest(chain[:1])
		if err != nil {
			return nil, apperror.New(422, "FILE_MANIFEST_INVALID", "备份清单不完整，无法浏览", err)
		}
		if shared {
			r.manifest = manifest
		}
	}
	if len(chain) > 1 {
		delta, err := decodeManifestDelta(item.Manifest)
		if err != nil {
			return nil, apperror.New(422, "FILE_MANIFEST_INVALID", "备份清单不完整，无法浏览", err)
		}
		if len(delta.Changed) != 0 || len(delta.Deleted) != 0 {
			// ApplyDelta 返回独立快照，不会修改其他恢复点共用的全量清单。
			manifest = manifest.ApplyDelta(delta)
			shared = false
		}
	}
	if shared && r.catalog != nil {
		return r.catalog, nil
	}
	catalog, err := backup.NewFileCatalog(ctx, manifest)
	if err != nil {
		return nil, apperror.New(422, "FILE_MANIFEST_INVALID", "无法建立备份目录，请检查重叠的源路径", err)
	}
	if shared {
		r.catalog = catalog
	}
	return catalog, nil
}

func (s *BackupRecordService) BrowseFiles(ctx context.Context, id uint, input BrowseFilesInput) (*FileBrowserPage, error) {
	if id == 0 || input.TaskID == 0 || input.CompareID == id || !input.Valid(input.CompareID != 0) {
		return nil, apperror.BadRequest("FILE_QUERY_INVALID", "请检查任务、恢复点和文件筛选条件", nil)
	}
	reader := fileCatalogReader{records: s.records}
	current, source, err := reader.fileOrigin(ctx, input.TaskID, id)
	if err != nil {
		return nil, err
	}
	result := &FileBrowserPage{Point: filePoint(current), NodeLocal: current.NodeID == 0}
	if source != nil {
		result.SourcePaths = source.SourcePaths
	}
	if current.NodeID != 0 && s.execution != nil && s.execution.nodeRepo != nil {
		node, err := s.execution.nodeRepo.FindByID(ctx, current.NodeID)
		if err != nil {
			return nil, apperror.Internal("BACKUP_RECORD_NODE_GET_FAILED", "无法读取备份执行节点", err)
		}
		result.NodeLocal = node != nil && node.IsLocal
	}
	var previous *backup.FileCatalog
	if input.CompareID != 0 {
		other, otherSource, err := reader.fileOrigin(ctx, current.TaskID, input.CompareID)
		if err != nil {
			return nil, err
		}
		if other.NodeID != current.NodeID || !sameFileSource(source, otherSource) {
			return nil, apperror.Conflict("FILE_POINT_MISMATCH", "只能对比来源明确、源路径和执行节点相同的文件备份", nil)
		}
		previous, err = reader.exactCatalog(ctx, other)
		if err != nil {
			return nil, err
		}
		point := filePoint(other)
		result.Compare = &point
	}
	catalog, err := reader.exactCatalog(ctx, current)
	if err != nil {
		return nil, err
	}
	result.CatalogPage, err = catalog.Browse(ctx, input.CatalogQuery, previous)
	if errors.Is(err, backup.ErrCatalogPath) {
		return nil, apperror.New(404, "FILE_DIRECTORY_NOT_FOUND", "当前恢复点中找不到该目录", err)
	}
	if err != nil {
		return nil, apperror.Internal("FILE_QUERY_FAILED", "无法浏览文件清单", err)
	}
	return result, nil
}
