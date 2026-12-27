package backup

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
)

var ErrCatalogQuery = errors.New("invalid file catalog query")

type CatalogQuery struct {
	OpenSingleRoot bool   `json:"openSingleRoot"`
	Directory      string `json:"directory"`
	Keyword        string `json:"keyword"`
	ExactName      bool   `json:"exactName"`
	Kind           string `json:"kind"`   // file / directory / link
	Change         string `json:"change"` // changed / added / modified / removed / unchanged
	Order          string `json:"order"`  // path / size / modified
	Page           int    `json:"page"`
	PageSize       int    `json:"pageSize"`
}

type CatalogRow struct {
	*CatalogEntry
	Change   string        `json:"change,omitempty"`
	Previous *CatalogEntry `json:"previous,omitempty"`
}

type CatalogCounts struct {
	Added     int `json:"added"`
	Modified  int `json:"modified"`
	Removed   int `json:"removed"`
	Unchanged int `json:"unchanged"`
}

type CatalogPage struct {
	Directory *CatalogEntry  `json:"directory"`
	Changes   *CatalogCounts `json:"changes,omitempty"`
	Entries   []CatalogRow   `json:"entries"`
	Total     int            `json:"total"`
	Page      int            `json:"page"`
	PageSize  int            `json:"pageSize"`
}

func (q CatalogQuery) Valid(comparing bool) bool {
	if q.Directory != "" && !ValidArchivePath(q.Directory) || len(q.Keyword) > 1024 ||
		q.Page < 0 || q.Page > 100000000 || q.PageSize < 0 || q.PageSize > 200 {
		return false
	}
	if q.ExactName && (!ValidArchivePath(q.Keyword) || strings.Contains(q.Keyword, "/")) {
		return false
	}
	if q.Kind != "" && q.Kind != "file" && q.Kind != "directory" && q.Kind != "link" {
		return false
	}
	if q.Order != "" && q.Order != "path" && q.Order != "size" && q.Order != "modified" {
		return false
	}
	switch q.Change {
	case "":
		return true
	case "changed", "added", "modified", "removed", "unchanged":
		return comparing
	default:
		return false
	}
}

// Browse 默认只展示直接子项，检索或比较时递归扫描当前目录。先过滤再分页，
// 包括已从当前版本删除的条目。排序以完整路径兜底，避免同名、同大小条目跨页漂移。
func (c *FileCatalog) Browse(ctx context.Context, q CatalogQuery, previous *FileCatalog) (*CatalogPage, error) {
	if !q.Valid(previous != nil) {
		return nil, ErrCatalogQuery
	}
	// 首次打开只有一个顶层目录的归档时，直接展示其内容，仍允许通过面包屑返回根目录。
	if q.OpenSingleRoot && previous == nil && q.Directory == "" && q.Keyword == "" && q.Kind == "" && len(c.entries) > 2 {
		for name, entry := range c.entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if name == "" || strings.Contains(name, "/") {
				continue
			}
			if q.Directory != "" || !entry.IsDir {
				q.Directory = ""
				break
			}
			q.Directory = name
		}
	}
	dir := c.Lookup(q.Directory)
	if dir == nil || !dir.IsDir {
		return nil, ErrCatalogPath
	}
	if q.PageSize == 0 {
		q.PageSize = 50
	}
	page := &CatalogPage{Directory: dir, Page: max(1, q.Page), PageSize: q.PageSize}
	if previous != nil {
		page.Changes = &CatalogCounts{}
	}
	keyword := strings.ToLower(q.Keyword)
	prefix := q.Directory
	if prefix != "" {
		prefix += "/"
	}
	recursive := keyword != "" || previous != nil || q.Kind != ""
	compare := func(a, b CatalogRow) int {
		if q.Order == "size" && a.Size != b.Size {
			return cmp.Compare(b.Size, a.Size)
		}
		if q.Order == "modified" {
			if a.ModifiedAt != nil && b.ModifiedAt != nil {
				if diff := b.ModifiedAt.Compare(*a.ModifiedAt); diff != 0 {
					return diff
				}
			} else if a.ModifiedAt != b.ModifiedAt {
				if a.ModifiedAt == nil {
					return 1
				}
				return -1
			}
		}
		if !recursive && a.IsDir != b.IsDir {
			if a.IsDir {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.Path, b.Path)
	}
	limit := int64(page.Page) * int64(page.PageSize)
	var cutoff CatalogRow
	// 历史预览通常只需三条，先留一个小缓冲区，其他查询随实际命中数扩容。
	rows := make([]CatalogRow, 0, 8)
	add := func(current, old *CatalogEntry) {
		entry := cmp.Or(current, old)
		name, inside := strings.CutPrefix(entry.Path, prefix)
		if !inside || name == "" || !recursive && strings.Contains(name, "/") {
			return
		}
		if q.Kind == "file" && (entry.IsDir || entry.LinkTarget != "") || q.Kind == "directory" && !entry.IsDir ||
			q.Kind == "link" && entry.LinkTarget == "" ||
			!q.ExactName && keyword != "" && !strings.Contains(strings.ToLower(name), keyword) {
			return
		}
		row := CatalogRow{CatalogEntry: entry}
		if previous != nil {
			switch {
			case old == nil:
				row.Change = "added"
				page.Changes.Added++
			case current == nil:
				row.Change = "removed"
				page.Changes.Removed++
			case metadataChanged(entry, old):
				row.Change, row.Previous = "modified", old
				page.Changes.Modified++
			default:
				row.Change = "unchanged"
				page.Changes.Unchanged++
			}
			if q.Change != "" && q.Change != row.Change && !(q.Change == "changed" && row.Change != "unchanged") {
				return
			}
		}
		page.Total++
		// 只需保留排在本页末尾之前的候选项。分批裁剪，后续更靠后的条目
		// 只参与计数。跨版本查找每个版本仅需三项，不必对全部命中排序。
		if cutoff.CatalogEntry != nil && compare(row, cutoff) >= 0 {
			return
		}
		rows = append(rows, row)
		if int64(len(rows)) == 2*limit {
			slices.SortFunc(rows, compare)
			rows = rows[:limit]
			cutoff = rows[limit-1]
		}
	}
	// 从历史记录定位时只返回该目录下的精确条目。大小写和首尾空格都是文件名的一部分。
	if q.ExactName {
		name := prefix + q.Keyword
		var old *CatalogEntry
		if previous != nil {
			old = previous.Lookup(name)
		}
		if entry := c.Lookup(name); entry != nil || old != nil {
			add(entry, old)
		}
		page.Page, page.Entries = 1, rows
		return page, ctx.Err()
	}
	for name, entry := range c.entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var old *CatalogEntry
		if previous != nil {
			old = previous.Lookup(name)
		}
		add(entry, old)
	}
	if previous != nil {
		for name, entry := range previous.entries {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if c.Lookup(name) == nil {
				add(nil, entry)
			}
		}
	}
	slices.SortFunc(rows, compare)
	page.Page = min(page.Page, max(1, (page.Total+q.PageSize-1)/q.PageSize))
	start := (page.Page - 1) * q.PageSize
	page.Entries = slices.Clone(rows[start:min(start+q.PageSize, len(rows))])
	return page, ctx.Err()
}

// 目录时间、大小常因子项变动而改变。只计算目录自身权限或类型的变化。
// 旧清单不含文件内容校验值，此处仅报告可从元数据确认的变化。
func metadataChanged(entry, old *CatalogEntry) bool {
	if entry.IsDir != old.IsDir || entry.LinkTarget != old.LinkTarget {
		return true
	}
	if entry.IsDir {
		return entry.ModifiedAt != nil && old.ModifiedAt != nil && entry.Mode != old.Mode
	}
	return entry.Size != old.Size || entry.Mode != old.Mode || !entry.ModifiedAt.Equal(*old.ModifiedAt)
}
