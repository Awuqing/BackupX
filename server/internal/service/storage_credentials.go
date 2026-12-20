package service

import (
	"slices"
	"sort"
	"strings"

	"backupx/server/internal/storage"
)

// 老版通用 rclone 配置允许后端自定义键。缺少可靠的字段定义时只回显路由标识。
// 同时处理历史记录里与结构体 JSON 标签大小写不一致的字段。
func (s *StorageTargetService) storageSensitiveFields(kind string, config map[string]any) []string {
	kind = storage.ParseProviderType(kind)
	factory, known := s.registry.Factory(kind)
	var fields []string
	if known {
		fields = slices.Clone(factory.SensitiveFields())
	}
	for key := range config {
		if slices.Contains(fields, key) {
			continue
		}
		hide := !known || (kind == storage.ProviderTypeRclone && key != "backend" && key != "root")
		if hide || slices.ContainsFunc(fields, func(field string) bool { return strings.EqualFold(key, field) }) {
			fields = append(fields, key)
		}
	}
	sort.Strings(fields)
	return fields
}
