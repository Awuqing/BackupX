package service

import (
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	"backupx/server/internal/storage/rclone"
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

// 内置存储使用 JSON 结构体读取配置，字段名大小写不敏感。先按相同规则合并，
// 避免掩码回填和实际使用的字段不一致。动态后端保留原始键名。
func normalizeStorageKeys(kind string, raw map[string]any) (map[string]any, error) {
	switch kind {
	case storage.TypeLocalDisk, storage.TypeFTP, storage.TypeWebDAV, storage.TypeS3, storage.TypeGoogleDrive, storage.TypeAliyunOSS, storage.TypeTencentCOS, storage.TypeQiniuKodo:
	default:
		return cloneMap(raw), nil
	}
	keys := []string{"basePath", "masterRelay", "endpoint", "username", "password", "host", "port", "useTLS", "region", "bucket", "forcePathStyle", "accessKeyId", "secretAccessKey", "minioCapacity", "minioMetricsToken", "internalNetwork", "clientId", "clientSecret", "refreshToken", "folderId", "redirectUri", "redirectUrl"}
	out := make(map[string]any, len(raw))
	for name, value := range raw {
		for _, key := range keys {
			if strings.EqualFold(name, key) {
				name = key
				break
			}
		}
		if _, ok := out[name]; ok {
			return nil, apperror.BadRequest("STORAGE_TARGET_DUPLICATE_FIELD", "存储配置不能包含重复字段", nil)
		}
		if kind == storage.TypeFTP && name == "port" {
			// 旧表单使用字符串，JSON 解码产生 float64。统一后再比较连接身份。
			if raw, ok := value.(string); ok {
				raw = strings.TrimSpace(raw)
				if raw == "" {
					raw = "21"
				}
				port, err := strconv.ParseUint(raw, 10, 16)
				if err != nil || port == 0 {
					return nil, invalidFTPPort()
				}
				value = float64(port)
			}
			if n, ok := value.(int); ok {
				value = float64(n)
			}
			port, ok := value.(float64)
			if !ok || port < 0 || port > 65535 || float64(int(port)) != port {
				return nil, invalidFTPPort()
			}
		}
		out[name] = value
	}
	return out, nil
}

func invalidFTPPort() error {
	return apperror.BadRequest("STORAGE_FTP_PORT_INVALID", "FTP 端口必须为 1 至 65535 的整数", nil)
}

// 仅允许沿用同一连接的凭据。通用后端的连接选项由插件定义，默认将变化视为新连接。
func storageConnectionChanged(kind string, current, next map[string]any) bool {
	var fields []string
	switch kind {
	case storage.TypeLocalDisk:
		return false
	case storage.TypeFTP:
		fields = []string{"host", "port", "username", "useTLS"}
	case storage.TypeWebDAV:
		fields = []string{"endpoint", "username"}
	case storage.TypeS3, storage.TypeAliyunOSS, storage.TypeTencentCOS, storage.TypeQiniuKodo:
		fields = []string{"endpoint", "bucket", "region", "accessKeyId", "forcePathStyle", "internalNetwork"}
	case storage.TypeGoogleDrive:
		fields = []string{"clientId"}
	default:
		for key := range next {
			switch key {
			case "root", "pass", "password", "key_file_pass":
				continue
			}
			fields = append(fields, key)
		}
	}
	for _, field := range fields {
		if kind == storage.TypeFTP && field == "port" {
			oldPort, _ := current[field].(float64)
			newPort, _ := next[field].(float64)
			if oldPort == 0 {
				oldPort = 21
			}
			if newPort == 0 {
				newPort = 21
			}
			if oldPort != newPort {
				return true
			}
			continue
		}
		if !reflect.DeepEqual(current[field], next[field]) {
			return true
		}
	}
	return false
}

func (s *StorageTargetService) mergeStorageCredentials(kind string, current, submitted map[string]any, format string) (map[string]any, error) {
	kind = storage.ParseProviderType(kind)
	before, err := normalizeStorageKeys(kind, current)
	if err != nil {
		return nil, err
	}
	input, err := normalizeStorageKeys(kind, submitted)
	if err != nil {
		return nil, err
	}
	switch format {
	case "", "rclone": // 兼容直接传入 rclone 格式的客户端。
	case "plain":
		if err := rclone.PreparePasswords(kind, input, before); err != nil {
			return nil, apperror.BadRequest("STORAGE_PASSWORD_INVALID", "无法处理存储密码，请重新输入", err)
		}
	default:
		return nil, apperror.BadRequest("STORAGE_PASSWORD_FORMAT", "不支持的存储密码格式", nil)
	}
	fields := s.storageSensitiveFields(kind, before)
	next := codec.MergeMaskedConfig(input, before, fields)
	changed := storageConnectionChanged(kind, before, next)
	for _, key := range fields {
		value, provided := input[key]
		// 显式 null 清除可选凭据，空字符串或掩码表示不修改。
		if provided && value == nil {
			delete(next, key)
			continue
		}
		text, ok := value.(string)
		keep := !provided || ok && (text == "" || codec.IsMaskedString(text))
		saved := before[key] != nil && before[key] != ""
		if keep && saved && changed {
			return nil, apperror.BadRequest("STORAGE_CREDENTIAL_REQUIRED", "存储连接已改变，请重新输入原有凭据或明确清除可选凭据", nil)
		}
		if keep && !saved {
			if ok && codec.IsMaskedString(text) {
				return nil, apperror.BadRequest("STORAGE_CREDENTIAL_REQUIRED", "没有可沿用的存储凭据，请重新填写", nil)
			}
			delete(next, key)
		}
	}
	return next, nil
}
