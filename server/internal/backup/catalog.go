package backup

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"strings"
	"time"
)

// FileCatalog 只索引本次请求中的归档元数据，不访问源文件或存储目标。
// 空路径是浏览器的虚拟根。tar 不一定包含源目录自身，CDC 则通常包含。
type FileCatalog struct {
	entries map[string]*CatalogEntry
}

type CatalogEntry struct {
	Path       string     `json:"path"`
	LinkTarget string     `json:"linkTarget,omitempty"`
	IsDir      bool       `json:"isDir"`
	Size       int64      `json:"size"` // 目录按其下所有文件的逻辑字节数汇总
	Files      int        `json:"files"`
	ModifiedAt *time.Time `json:"modifiedAt,omitempty"`
	Mode       uint32     `json:"mode"`
}

var (
	ErrInvalidManifest = errors.New("invalid file manifest")
	ErrCatalogPath     = errors.New("path is absent from file catalog")
)

func ValidArchivePath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsRune(name, 0)
}

func NewFileCatalog(ctx context.Context, manifest Manifest) (*FileCatalog, error) {
	entries := make(map[string]*CatalogEntry, len(manifest.Entries)+1)
	entries[""] = &CatalogEntry{IsDir: true}
	for _, item := range manifest.Entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !ValidArchivePath(item.Path) || item.Size < 0 || entries[item.Path] != nil {
			return nil, ErrInvalidManifest
		}
		if item.LinkTarget != "" {
			if _, err := archiveLinkTarget(item.Path, item.LinkTarget); err != nil || item.IsDir {
				return nil, ErrInvalidManifest
			}
		}
		modified := time.Unix(0, item.ModTimeNs).UTC()
		entry := &CatalogEntry{Path: item.Path, IsDir: item.IsDir, Mode: item.Mode, ModifiedAt: &modified, LinkTarget: item.LinkTarget}
		if !item.IsDir {
			entry.Size = item.Size
			entry.Files = 1
		}
		entries[item.Path] = entry
	}

	// 清单顺序不固定。先登记所有显式条目，再补齐父目录，每个文件只向祖先累加一次。
	for _, item := range manifest.Entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for name := item.Path; name != ""; {
			name = archiveParent(name)
			parent := entries[name]
			if parent == nil {
				parent = &CatalogEntry{Path: name, IsDir: true}
				entries[name] = parent
			} else if !parent.IsDir {
				return nil, ErrInvalidManifest
			}
			if !item.IsDir {
				if item.Size > math.MaxInt64-parent.Size {
					return nil, ErrInvalidManifest
				}
				parent.Size += item.Size
				parent.Files++
			}
		}
	}
	return &FileCatalog{entries: entries}, nil
}

func archiveParent(name string) string {
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		return name[:i]
	}
	return ""
}

func (c *FileCatalog) Lookup(name string) *CatalogEntry {
	return c.entries[name]
}

// Selection 只接受清单内的路径，移除重复项和已由父目录覆盖的子项，保持用户选择顺序。
func (c *FileCatalog) Selection(paths []string) ([]*CatalogEntry, error) {
	selected := make(map[string]bool, len(paths))
	for _, name := range paths {
		if name == "" || c.entries[name] == nil {
			return nil, ErrCatalogPath
		}
		selected[name] = true
	}
	items := make([]*CatalogEntry, 0, len(selected))
	for _, name := range paths {
		if !selected[name] {
			continue
		}
		selected[name] = false
		covered := false
		for parent := archiveParent(name); parent != ""; parent = archiveParent(parent) {
			if _, ok := selected[parent]; ok {
				covered = true
				break
			}
		}
		if !covered {
			items = append(items, c.entries[name])
		}
	}
	return items, nil
}
