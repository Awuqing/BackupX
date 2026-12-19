package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type BackupRecordListInput repository.BackupRecordListOptions

type BackupRecordPage = RecordPage[BackupRecordSummary]

type BackupRecordSummary struct {
	ID                  uint       `json:"id"`
	TaskID              uint       `json:"taskId"`
	TaskName            string     `json:"taskName"`
	StorageTargetID     uint       `json:"storageTargetId"`
	StorageTargetName   string     `json:"storageTargetName"`
	Status              string     `json:"status"`
	FileName            string     `json:"fileName"`
	FileSize            int64      `json:"fileSize"`
	Checksum            string     `json:"checksum"`
	StoragePath         string     `json:"storagePath"`
	StorageTransferMode string     `json:"storageTransferMode,omitempty"`
	DurationSeconds     int        `json:"durationSeconds"`
	ErrorMessage        string     `json:"errorMessage"`
	StartedAt           time.Time  `json:"startedAt"`
	CompletedAt         *time.Time `json:"completedAt,omitempty"`
	Locked              bool       `json:"locked"`
	BackupKind          string     `json:"backupKind"`
}

type BackupRecordDetail struct {
	TaskType          string                  `json:"taskType"`
	StorageTargetType string                  `json:"storageTargetType"`
	NodeID            uint                    `json:"nodeId"`
	NodeName          string                  `json:"nodeName,omitempty"`
	NodeLocal         bool                    `json:"nodeLocal"`
	BaseRecordID      uint                    `json:"baseRecordId,omitempty"`
	HasManifest       bool                    `json:"hasManifest"`
	MySQLCheckpoint   *backup.MySQLCheckpoint `json:"mysqlCheckpoint,omitempty"`
	BackupRecordSummary
	LogContent           string                    `json:"logContent"`
	LogEvents            []backup.LogEvent         `json:"logEvents,omitempty"`
	StorageUploadResults []StorageUploadResultItem `json:"storageUploadResults,omitempty"`
}

type BackupRecordService struct {
	records   repository.BackupRecordRepository
	execution *BackupExecutionService
	logHub    *backup.LogHub
}

func NewBackupRecordService(records repository.BackupRecordRepository, execution *BackupExecutionService, logHub *backup.LogHub) *BackupRecordService {
	return &BackupRecordService{records: records, execution: execution, logHub: logHub}
}

func (s *BackupRecordService) List(ctx context.Context, input BackupRecordListInput) ([]BackupRecordSummary, error) {
	input.Status = strings.TrimSpace(input.Status)
	input.SummaryOnly = true
	items, err := s.records.List(ctx, repository.BackupRecordListOptions(input))
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_LIST_FAILED", "无法获取备份记录列表", err)
	}
	result := make([]BackupRecordSummary, 0, len(items))
	for _, item := range items {
		result = append(result, toBackupRecordSummary(&item))
	}
	return result, nil
}

func (s *BackupRecordService) Page(ctx context.Context, input BackupRecordListInput, page, size int) (*RecordPage[BackupRecordSummary], error) {
	input.Status = strings.TrimSpace(input.Status)
	return loadRecordPage(input.Status, page, size, func() (map[string]int64, error) {
		scope := repository.BackupRecordListOptions(input)
		scope.Status = ""
		return s.records.CountByStatus(ctx, scope)
	}, func(limit, offset int) ([]BackupRecordSummary, error) {
		input.Limit, input.Offset = limit, offset
		return s.List(ctx, input)
	})
}

func (s *BackupRecordService) Get(ctx context.Context, id uint) (*BackupRecordDetail, error) {
	item, err := s.records.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_GET_FAILED", "无法获取备份记录详情", err)
	}
	if item == nil {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", err)
	}
	var nodes repository.NodeRepository
	if s.execution != nil {
		nodes = s.execution.nodeRepo
	}
	return toBackupRecordDetail(ctx, item, s.logHub, nodes)
}

// BackupContentEntry 描述备份内单个条目（文件或目录），用于内容浏览。
type BackupContentEntry struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	IsDir bool   `json:"isDir"`
}

// BackupRecordContents 是一次备份的内容清单视图。
type BackupRecordContents struct {
	RecordID    uint                 `json:"recordId"`
	Total       int                  `json:"total"`
	Truncated   bool                 `json:"truncated"`
	BasedOnFull uint                 `json:"basedOnFull,omitempty"` // 差异记录时，清单取自该基线全量
	Entries     []BackupContentEntry `json:"entries"`
}

const backupContentsMaxEntries = 10000

// ListContents 返回某备份记录的文件清单（仅文件类型的新全量备份会记录清单）。
// 差异记录回退到其基线全量的清单，近似展示恢复后的目录结构。无清单时返回明确错误。
func (s *BackupRecordService) ListContents(ctx context.Context, id uint) (*BackupRecordContents, error) {
	item, err := s.records.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_GET_FAILED", "无法获取备份记录", err)
	}
	if item == nil {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", nil)
	}
	manifestJSON := item.Manifest
	basedOnFull := uint(0)
	if item.BackupKind == model.BackupKindDifferential {
		chain, chainErr := loadBackupChain(ctx, s.records, item)
		if chainErr != nil {
			return nil, apperror.New(422, "BACKUP_CONTENTS_CHAIN_INVALID", "无法读取差异备份的全量基线", chainErr)
		}
		if strings.TrimSpace(manifestJSON) == "" {
			manifestJSON = chain[0].Manifest
			basedOnFull = chain[0].ID
		}
	}
	if strings.TrimSpace(manifestJSON) == "" {
		return nil, apperror.New(422, "BACKUP_CONTENTS_UNAVAILABLE", "该备份未记录文件清单（仅文件类型的新全量备份支持内容浏览），请重新执行一次全量备份后再试。", nil)
	}
	manifest, decErr := backup.DecodeManifest([]byte(manifestJSON))
	if decErr != nil {
		return nil, apperror.Internal("BACKUP_CONTENTS_DECODE_FAILED", "解析备份清单失败", decErr)
	}
	entries := manifest.Entries
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	total := len(entries)
	truncated := false
	if total > backupContentsMaxEntries {
		entries = entries[:backupContentsMaxEntries]
		truncated = true
	}
	result := &BackupRecordContents{RecordID: item.ID, Total: total, Truncated: truncated, BasedOnFull: basedOnFull, Entries: make([]BackupContentEntry, 0, len(entries))}
	for _, e := range entries {
		result.Entries = append(result.Entries, BackupContentEntry{Path: e.Path, Size: e.Size, IsDir: e.IsDir})
	}
	return result, nil
}

func (s *BackupRecordService) SubscribeLogs(ctx context.Context, id uint, buffer int) (<-chan backup.LogEvent, func(), error) {
	return subscribeRecordLogs(s.logHub, id, buffer, func() (string, error) {
		item, err := s.records.FindByID(ctx, id)
		if err != nil {
			return "", apperror.Internal("BACKUP_RECORD_GET_FAILED", "无法获取备份记录详情", err)
		}
		if item == nil {
			return "", apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", err)
		}
		return item.Status, nil
	})
}

func (s *BackupRecordService) Download(ctx context.Context, id uint) (*DownloadedArtifact, error) {
	return s.execution.DownloadRecord(ctx, id)
}

func (s *BackupRecordService) Delete(ctx context.Context, id uint) error {
	return s.execution.DeleteRecord(ctx, id)
}

// SetLock 设置或解除备份记录的保留锁定（法律保留）。
// 锁定后该记录免于保留期/数量自动清理，且禁止手动删除，直至显式解锁。
func (s *BackupRecordService) SetLock(ctx context.Context, id uint, locked bool) (*BackupRecordDetail, error) {
	found, err := s.records.SetLocked(ctx, id, locked)
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_LOCK_FAILED", "无法更新备份锁定状态", err)
	}
	if !found {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", nil)
	}
	return s.Get(ctx, id)
}

func toBackupRecordSummary(item *model.BackupRecord) BackupRecordSummary {
	return BackupRecordSummary{
		ID:                  item.ID,
		TaskID:              item.TaskID,
		TaskName:            item.Task.Name,
		StorageTargetID:     item.StorageTargetID,
		StorageTargetName:   item.StorageTarget.Name,
		Status:              item.Status,
		FileName:            item.FileName,
		FileSize:            item.FileSize,
		Checksum:            item.Checksum,
		StoragePath:         item.StoragePath,
		StorageTransferMode: item.StorageTransferMode,
		DurationSeconds:     item.DurationSeconds,
		ErrorMessage:        item.ErrorMessage,
		StartedAt:           item.StartedAt,
		CompletedAt:         item.CompletedAt,
		Locked:              item.Locked,
		BackupKind:          item.BackupKind,
	}
}

func toBackupRecordDetail(ctx context.Context, item *model.BackupRecord, logHub *backup.LogHub, nodes repository.NodeRepository) (*BackupRecordDetail, error) {
	detail := &BackupRecordDetail{
		BackupRecordSummary: toBackupRecordSummary(item), LogContent: item.LogContent,
		TaskType: item.Task.Type, StorageTargetType: item.StorageTarget.Type,
		NodeID: item.NodeID, NodeLocal: item.NodeID == 0,
		BaseRecordID: item.BaseRecordID, HasManifest: strings.TrimSpace(item.Manifest) != "",
	}
	// 节点池的实际执行位置保存在记录上，任务的当前配置可能已变化。
	if item.NodeID != 0 && nodes != nil {
		node, err := nodes.FindByID(ctx, item.NodeID)
		if err != nil {
			return nil, apperror.Internal("BACKUP_RECORD_NODE_GET_FAILED", "无法读取备份执行节点", err)
		}
		if node != nil {
			detail.NodeName, detail.NodeLocal = node.Name, node.IsLocal
		}
	}
	if item.MySQLCheckpoint != "" {
		var checkpoint backup.MySQLCheckpoint
		if err := json.Unmarshal([]byte(item.MySQLCheckpoint), &checkpoint); err == nil {
			detail.MySQLCheckpoint = &checkpoint
		}
	}
	if item.Status == "running" && logHub != nil {
		events := logHub.Snapshot(item.ID)
		detail.LogEvents = events
		if len(events) > 0 {
			lines := make([]string, 0, len(events))
			for _, event := range events {
				lines = append(lines, event.Message)
			}
			detail.LogContent = strings.Join(lines, "\n")
		}
	}
	// 解析多目标上传结果
	if strings.TrimSpace(item.StorageUploadResults) != "" {
		var uploadResults []StorageUploadResultItem
		if err := json.Unmarshal([]byte(item.StorageUploadResults), &uploadResults); err == nil {
			detail.StorageUploadResults = uploadResults
		}
	}
	return detail, nil
}
