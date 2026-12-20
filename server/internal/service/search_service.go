package service

import (
	"context"
	"strconv"
	"strings"

	"backupx/server/internal/repository"
)

// SearchService 跨任务/存储目标/最近备份记录的全局搜索。
// 设计权衡：
//   - 关键词只搜最近 100 条备份记录，#数字 走主键精确查找
//   - 所有 Name / Description / Tags / 文件名字段都做 Contains 匹配
//   - 返回结果按类型分组，前端分栏展示
type SearchService struct {
	tasks   repository.BackupTaskRepository
	records repository.BackupRecordRepository
	targets repository.StorageTargetRepository
	nodes   repository.NodeRepository
}

func NewSearchService(
	tasks repository.BackupTaskRepository,
	records repository.BackupRecordRepository,
	targets repository.StorageTargetRepository,
	nodes repository.NodeRepository,
) *SearchService {
	return &SearchService{tasks: tasks, records: records, targets: targets, nodes: nodes}
}

// SearchResultItem 统一结果项。
// URL 前端据此生成跳转链接，Highlight 显示匹配字段。
type SearchResultItem struct {
	Kind      string `json:"kind"` // task | record | storage | node
	ID        uint   `json:"id"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle,omitempty"`
	Highlight string `json:"highlight,omitempty"`
	URL       string `json:"url"`
}

// SearchResult 全局搜索总结果。
type SearchResult struct {
	Query       string             `json:"query"`
	Tasks       []SearchResultItem `json:"tasks"`
	Records     []SearchResultItem `json:"records"`
	Storage     []SearchResultItem `json:"storage"`
	Nodes       []SearchResultItem `json:"nodes"`
	TotalCount  int                `json:"totalCount"`
	Unavailable []string           `json:"unavailable,omitempty"`
}

// Search 执行全局搜索。空 query 返回空结果。
// 每类最多返回 10 条，避免页面过长。
func (s *SearchService) Search(ctx context.Context, query string) (*SearchResult, error) {
	q := strings.TrimSpace(query)
	result := &SearchResult{Query: q, Tasks: []SearchResultItem{}, Records: []SearchResultItem{}, Storage: []SearchResultItem{}, Nodes: []SearchResultItem{}}
	if q == "" {
		return result, nil
	}
	lowerQ := strings.ToLower(q)
	var exactID uint
	if digits, found := strings.CutPrefix(q, "#"); found {
		if id, err := strconv.ParseUint(digits, 10, strconv.IntSize); err == nil {
			exactID = uint(id)
		}
	}
	matches := func(id uint, fields ...string) bool {
		if exactID > 0 {
			return id == exactID
		}
		return matchesAny(lowerQ, fields...)
	}

	// 搜任务
	if s.tasks != nil {
		if items, err := s.tasks.List(ctx, repository.BackupTaskListOptions{SearchOnly: true}); err == nil {
			for _, item := range items {
				if !matches(item.ID, item.Name, item.Type, item.Tags, item.SourcePath, item.DBHost, item.DBName, item.NodePoolTag) {
					continue
				}
				hl := firstMatch(lowerQ, item.Name, item.Tags)
				result.Tasks = append(result.Tasks, SearchResultItem{
					Kind:      "task",
					ID:        item.ID,
					Title:     item.Name,
					Subtitle:  item.Type,
					Highlight: hl,
					URL:       "/backup/tasks?taskId=" + itoaUint(item.ID),
				})
				if len(result.Tasks) >= 10 {
					break
				}
			}
		} else {
			result.Unavailable = append(result.Unavailable, "task")
		}
	}

	// 搜存储目标
	if s.targets != nil {
		if items, err := s.targets.List(ctx); err == nil {
			for _, item := range items {
				if !matches(item.ID, item.Name, item.Description, item.Type) {
					continue
				}
				hl := firstMatch(lowerQ, item.Name, item.Type)
				result.Storage = append(result.Storage, SearchResultItem{
					Kind:      "storage",
					ID:        item.ID,
					Title:     item.Name,
					Subtitle:  item.Type,
					Highlight: hl,
					URL:       "/storage-targets?storageTargetId=" + itoaUint(item.ID),
				})
				if len(result.Storage) >= 10 {
					break
				}
			}
		} else {
			result.Unavailable = append(result.Unavailable, "storage")
		}
	}

	// 搜节点
	if s.nodes != nil {
		if items, err := s.nodes.List(ctx); err == nil {
			for _, item := range items {
				if !matches(item.ID, item.Name, item.Hostname, item.IPAddress, item.Labels, item.AgentVer) {
					continue
				}
				hl := firstMatch(lowerQ, item.Name, item.Hostname, item.IPAddress, item.Labels, item.AgentVer)
				result.Nodes = append(result.Nodes, SearchResultItem{
					Kind:      "node",
					ID:        item.ID,
					Title:     item.Name,
					Subtitle:  item.Hostname,
					Highlight: hl,
					URL:       "/nodes?nodeId=" + itoaUint(item.ID),
				})
				if len(result.Nodes) >= 10 {
					break
				}
			}
		} else {
			result.Unavailable = append(result.Unavailable, "node")
		}
	}

	// 关键词查询有范围限制，记录编号可定位更早的备份。
	if s.records != nil {
		options := repository.BackupRecordListOptions{Limit: 100, SummaryOnly: true}
		if exactID > 0 {
			options.RecordID = &exactID
		}
		if items, err := s.records.List(ctx, options); err == nil {
			for _, item := range items {
				if !matches(item.ID, item.FileName, item.StoragePath, item.Task.Name, item.Checksum) {
					continue
				}
				hl := firstMatch(lowerQ, item.FileName, item.StoragePath)
				title := strings.TrimSpace(item.FileName)
				if title == "" {
					title = "#" + itoaUint(item.ID)
				}
				result.Records = append(result.Records, SearchResultItem{
					Kind:      "record",
					ID:        item.ID,
					Title:     title,
					Subtitle:  item.Task.Name,
					Highlight: hl,
					URL:       "/backup/records?recordId=" + itoaUint(item.ID),
				})
				if len(result.Records) >= 10 {
					break
				}
			}
		} else {
			result.Unavailable = append(result.Unavailable, "record")
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result.TotalCount = len(result.Tasks) + len(result.Records) + len(result.Storage) + len(result.Nodes)
	return result, nil
}

// matchesAny 忽略大小写匹配任一字段。
func matchesAny(lowerQ string, fields ...string) bool {
	for _, f := range fields {
		if f == "" {
			continue
		}
		if strings.Contains(strings.ToLower(f), lowerQ) {
			return true
		}
	}
	return false
}

// firstMatch 返回第一个匹配的字段值（用于 Highlight）。
func firstMatch(lowerQ string, fields ...string) string {
	for _, f := range fields {
		if f == "" {
			continue
		}
		if strings.Contains(strings.ToLower(f), lowerQ) {
			return f
		}
	}
	return ""
}

func itoaUint(v uint) string {
	return strconv.FormatUint(uint64(v), 10)
}
