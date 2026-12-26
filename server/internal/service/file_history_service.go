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

// 文件历史有两种入口。精确路径必须绑定原恢复点，以免更换源目录后混入同名文件。
// 关键词查找则覆盖任务中的不同来源，逐个标出当时的源目录。
type FileHistoryInput struct {
	TaskID   uint   `json:"taskId"`
	BeforeID uint   `json:"beforeId"`
	AnchorID uint   `json:"anchorId"`
	Path     string `json:"path"`
	Keyword  string `json:"keyword"`
}

type FileHistoryItem struct {
	Point       repository.FilePoint   `json:"point"`
	Status      string                 `json:"status"` // present / absent / unavailable / differentSource
	SourcePaths []string               `json:"sourcePaths,omitempty"`
	Matches     []*backup.CatalogEntry `json:"matches,omitempty"`
	Total       int                    `json:"total"`
}

type FileHistoryPage struct {
	Items        []FileHistoryItem `json:"items"`
	NextBeforeID uint              `json:"nextBeforeId,omitempty"`
}

func (s *BackupRecordService) FileHistory(ctx context.Context, input FileHistoryInput) (*FileHistoryPage, error) {
	reader := fileCatalogReader{records: s.records}
	var anchor *model.BackupRecord
	var origin *BackupSource
	if input.Path != "" {
		if !backup.ValidArchivePath(input.Path) || input.AnchorID == 0 || input.Keyword != "" {
			return nil, apperror.BadRequest("FILE_HISTORY_INVALID", "请选择一个恢复点和清单中的相对路径", nil)
		}
		var err error
		anchor, origin, err = reader.fileOrigin(ctx, input.TaskID, input.AnchorID)
		if err != nil {
			return nil, err
		}
		anchor = &model.BackupRecord{ID: anchor.ID, NodeID: anchor.NodeID}
	} else if input.AnchorID != 0 || strings.TrimSpace(input.Keyword) == "" || len(input.Keyword) > 1024 {
		return nil, apperror.BadRequest("FILE_HISTORY_INVALID", "请输入文件名或部分路径", nil)
	}
	// 每次只检查一小批恢复点，逐份释放大清单，下一批由调用者按游标取回。
	points, err := s.FilePoints(ctx, input.TaskID, input.BeforeID, 8)
	if err != nil {
		return nil, err
	}
	result := &FileHistoryPage{NextBeforeID: points.NextBeforeID, Items: make([]FileHistoryItem, 0, len(points.Items))}
	for _, point := range points.Items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item := FileHistoryItem{Point: point, Status: "unavailable"}
		if point.HasManifest {
			err := reader.matchFilePoint(ctx, input, anchor, origin, &item)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				var appErr *apperror.AppError
				if !errors.As(err, &appErr) || appErr.Status >= 500 {
					return nil, err
				}
				// 记录刚好被清理、缺失基线或清单损坏，均不能断言文件不存在。
			}
		}
		result.Items = append(result.Items, item)
	}
	return result, nil
}

func (r *fileCatalogReader) matchFilePoint(ctx context.Context, input FileHistoryInput, anchor *model.BackupRecord, origin *BackupSource, item *FileHistoryItem) error {
	record, source, err := r.fileOrigin(ctx, input.TaskID, item.Point.ID)
	if err != nil {
		return err
	}
	if source != nil {
		item.SourcePaths = source.SourcePaths
	}
	if anchor != nil && record.ID != anchor.ID && (record.NodeID != anchor.NodeID || !sameFileSource(source, origin)) {
		item.Status = "differentSource"
		return nil
	}
	catalog, err := r.exactCatalog(ctx, record)
	if err != nil {
		return err
	}
	if input.Path != "" {
		if match := catalog.Lookup(input.Path); match != nil {
			item.Matches = []*backup.CatalogEntry{match}
			item.Total = 1
		}
	} else {
		page, err := catalog.Browse(ctx, backup.CatalogQuery{Keyword: input.Keyword, PageSize: 3}, nil)
		if err != nil {
			return err
		}
		item.Total = page.Total
		for _, match := range page.Entries {
			item.Matches = append(item.Matches, match.CatalogEntry)
		}
	}
	item.Status = "absent"
	if item.Total > 0 {
		item.Status = "present"
	}
	return nil
}
