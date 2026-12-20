package rclone

import (
	"fmt"
	"strings"

	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/obscure"
)

// PreparePasswords 仅转换本次表单显式提交的密码。rclone 的选项格式不提供
// 存储保护，转换后的配置仍然需要由服务层整体加密。
func PreparePasswords(kind string, submitted, previous map[string]any) error {
	switch kind {
	case storage.TypeFTP, storage.TypeWebDAV:
		return preparePassword(submitted, "password")
	case storage.ProviderTypeRclone:
		backend, ok := submitted["backend"]
		if !ok {
			backend = previous["backend"]
		}
		name, _ := backend.(string)
		kind = strings.TrimSpace(name)
	}
	for _, info := range fs.Registry {
		if info.Name != kind {
			continue
		}
		for _, opt := range info.Options {
			if opt.IsPassword {
				if err := preparePassword(submitted, opt.Name); err != nil {
					return err
				}
			}
		}
		break
	}
	return nil
}

func preparePassword(submitted map[string]any, key string) error {
	value := submitted[key]
	if value == nil {
		return nil
	}
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("invalid password field type")
	}
	if text == "" || codec.IsMaskedString(text) {
		return nil
	}
	encoded, err := obscure.Obscure(text)
	if err != nil {
		return fmt.Errorf("prepare rclone password: %w", err)
	}
	submitted[key] = encoded
	return nil
}
