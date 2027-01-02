package service

import (
	"context"
	"encoding/json"
	"errors"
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
	UploadedTargets     int        `json:"uploadedTargets,omitempty"`
	FailedTargets       int        `json:"failedTargets,omitempty"`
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
	Source            *BackupSource           `json:"source,omitempty"`
	SourceInvalid     bool                    `json:"sourceInvalid,omitempty"`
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

type ArchiveConflictPage struct {
	Items    []repository.ArchiveConflict `json:"items"`
	Total    int                          `json:"total"`
	Page     int                          `json:"page"`
	PageSize int                          `json:"pageSize"`
}

// 按需检查整个数据库，避免普通列表和运行中记录的轮询反复扫描历史。
// 先跨任务确定共享对象，再按原任务收窄结果。无原始记录的副本可在全局范围查看。
func (s *BackupRecordService) ArchiveConflicts(ctx context.Context, taskID uint, page, size int) (*ArchiveConflictPage, error) {
	if page < 1 || size < 1 || size > 100 {
		return nil, apperror.BadRequest("BACKUP_RECORD_FILTER_INVALID", "页码必须为正整数，每页 1 至 100 条", nil)
	}
	conflicts, err := s.records.ArchiveConflicts(ctx)
	if err != nil {
		return nil, apperror.Internal("BACKUP_OBJECT_CHECK_FAILED", "无法核对归档路径", err)
	}
	if taskID > 0 {
		filtered := conflicts[:0]
		for _, item := range conflicts {
			if item.TaskID == taskID {
				filtered = append(filtered, item)
			}
		}
		conflicts = filtered
	}
	total := len(conflicts)
	page = min(page, max(1, (total+size-1)/size))
	offset := (page - 1) * size
	items := append([]repository.ArchiveConflict{}, conflicts[offset:min(total, offset+size)]...)
	return &ArchiveConflictPage{Items: items, Total: total, Page: page, PageSize: size}, nil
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

// contentManifest 还原指定时点的完整清单。只有未存变更集的旧差异记录需要标明近似基线。
func contentManifest(chain []model.BackupRecord) (backup.Manifest, uint, error) {
	if len(chain) == 0 || strings.TrimSpace(chain[0].Manifest) == "" {
		return backup.Manifest{}, 0, apperror.New(422, "BACKUP_CONTENTS_UNAVAILABLE", "该备份未记录文件清单，请重新执行一次文件全量备份后再试。", nil)
	}
	manifest, err := backup.DecodeManifest([]byte(chain[0].Manifest))
	if err != nil || manifest.Entries == nil {
		return backup.Manifest{}, 0, apperror.Internal("BACKUP_CONTENTS_DECODE_FAILED", "解析备份清单失败", err)
	}
	if len(chain) == 1 {
		return manifest, 0, nil
	}
	if strings.TrimSpace(chain[1].Manifest) == "" {
		return manifest, chain[0].ID, nil
	}
	delta, err := decodeManifestDelta(chain[1].Manifest)
	if err != nil {
		return backup.Manifest{}, 0, err
	}
	return manifest.ApplyDelta(delta), 0, nil
}

func decodeManifestDelta(raw string) (backup.ManifestDelta, error) {
	var delta backup.ManifestDelta
	if err := json.Unmarshal([]byte(raw), &delta); err != nil || delta.Changed == nil {
		return backup.ManifestDelta{}, apperror.Internal("BACKUP_CONTENTS_DECODE_FAILED", "解析差异清单失败", err)
	}
	return delta, nil
}

// ListContents 合并差异变更后再排序和截断，避免漏掉基线截断范围之外的新文件。
func (s *BackupRecordService) ListContents(ctx context.Context, id uint) (*BackupRecordContents, error) {
	item, err := s.records.FindManifest(ctx, id)
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_GET_FAILED", "无法获取备份记录", err)
	}
	if item == nil {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", nil)
	}
	if item.BackupKind == model.BackupKindBinlog {
		return nil, apperror.New(422, "BACKUP_CONTENTS_UNAVAILABLE", "日志归档不支持文件浏览", nil)
	}
	chain, err := resolveBackupChain(ctx, item, s.records.FindManifest)
	if err != nil {
		return nil, apperror.New(422, "BACKUP_CONTENTS_CHAIN_INVALID", "无法读取差异备份的全量基线", err)
	}
	manifest, basedOnFull, err := contentManifest(chain)
	if err != nil {
		return nil, err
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

func acquireBackupUse(records repository.BackupRecordRepository, id uint) (func(), error) {
	release := records.TryUse(id)
	if release == nil {
		return nil, apperror.Conflict("BACKUP_RECORD_REMOVING", "正在删除该备份，请刷新记录", nil)
	}
	return release, nil
}

// SetLock 设置或解除备份记录的保留锁定（法律保留）。
// 锁定后该记录免于保留期/数量自动清理，且禁止手动删除，直至显式解锁。
func (s *BackupRecordService) SetLock(ctx context.Context, id uint, locked bool) (*BackupRecordDetail, error) {
	release, err := acquireBackupUse(s.records, id)
	if err != nil {
		return nil, err
	}
	defer release()
	found, err := s.records.SetLocked(ctx, id, locked)
	if errors.Is(err, repository.ErrRetentionInProgress) {
		return nil, apperror.Conflict("BACKUP_RECORD_REMOVING", "备份正在清理，无法更改保留锁", nil)
	}
	if err != nil {
		return nil, apperror.Internal("BACKUP_RECORD_LOCK_FAILED", "无法更新备份锁定状态", err)
	}
	if !found {
		return nil, apperror.New(404, "BACKUP_RECORD_NOT_FOUND", "备份记录不存在", nil)
	}
	return s.Get(ctx, id)
}

func toBackupRecordSummary(item *model.BackupRecord) BackupRecordSummary {
	return summarizeBackupRecord(item, parseStorageResults(item.StorageUploadResults))
}

func parseStorageResults(raw string) []StorageUploadResultItem {
	if raw == "" {
		return nil
	}
	var results []StorageUploadResultItem
	if err := json.Unmarshal([]byte(raw), &results); err != nil {
		return nil
	}
	return results
}

func summarizeBackupRecord(item *model.BackupRecord, results []StorageUploadResultItem) BackupRecordSummary {
	summary := BackupRecordSummary{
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
	for _, result := range results {
		switch result.Status {
		case model.BackupRecordStatusSuccess:
			summary.UploadedTargets++
		case model.BackupRecordStatusFailed:
			summary.FailedTargets++
		}
	}
	return summary
}

func toBackupRecordDetail(ctx context.Context, item *model.BackupRecord, logHub *backup.LogHub, nodes repository.NodeRepository) (*BackupRecordDetail, error) {
	results := parseStorageResults(item.StorageUploadResults)
	detail := &BackupRecordDetail{
		BackupRecordSummary: summarizeBackupRecord(item, results), LogContent: item.LogContent,
		StorageUploadResults: results,
		TaskType:             item.Task.Type, StorageTargetType: item.StorageTarget.Type,
		NodeID: item.NodeID, NodeLocal: item.NodeID == 0,
		BaseRecordID: item.BaseRecordID, HasManifest: strings.TrimSpace(item.Manifest) != "",
	}
	if source, err := readBackupSource(item); err != nil {
		detail.SourceInvalid = true
		detail.TaskType = ""
	} else if kind := recordedType(item, source); kind != "" {
		detail.Source = source
		detail.TaskType = kind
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
	return detail, nil
}
