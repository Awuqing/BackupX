package service

import (
	"context"
	"fmt"
	"strings"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/security"
	"backupx/server/internal/storage/codec"
)

const (
	jwtSecretKey     = "security.jwt_secret"
	encryptionKeyKey = "security.encryption_key"
)

type ResolvedSecurity struct {
	JWTSecret     string
	EncryptionKey string
}

// ExistingConfigCipher 供离线维护命令读取既有配置，不能触发初始化或覆盖已保存的密钥。
func ExistingConfigCipher(ctx context.Context, cfg config.SecurityConfig, repo repository.SystemConfigRepository) (*codec.ConfigCipher, error) {
	if strings.TrimSpace(cfg.EncryptionKey) != "" {
		return codec.NewConfigCipher(cfg.EncryptionKey), nil
	}
	stored, err := repo.GetByKey(ctx, encryptionKeyKey)
	if err != nil {
		return nil, fmt.Errorf("读取配置密钥失败: %w", err)
	}
	if stored == nil || strings.TrimSpace(stored.Value) == "" {
		return nil, fmt.Errorf("未找到已有配置密钥，请检查配置文件与数据库")
	}
	return codec.NewConfigCipher(stored.Value), nil
}

func ResolveSecurity(ctx context.Context, cfg config.SecurityConfig, repo repository.SystemConfigRepository) (ResolvedSecurity, error) {
	jwtSecret, err := ensureSecurityValue(ctx, repo, jwtSecretKey, cfg.JWTSecret, 48)
	if err != nil {
		return ResolvedSecurity{}, fmt.Errorf("resolve jwt secret: %w", err)
	}
	encryptionKey, err := ensureSecurityValue(ctx, repo, encryptionKeyKey, cfg.EncryptionKey, 48)
	if err != nil {
		return ResolvedSecurity{}, fmt.Errorf("resolve encryption key: %w", err)
	}
	return ResolvedSecurity{JWTSecret: jwtSecret, EncryptionKey: encryptionKey}, nil
}

func ensureSecurityValue(ctx context.Context, repo repository.SystemConfigRepository, key, configuredValue string, size int) (string, error) {
	if strings.TrimSpace(configuredValue) != "" {
		if err := repo.Upsert(ctx, &model.SystemConfig{Key: key, Value: configuredValue, Encrypted: false}); err != nil {
			return "", err
		}
		return configuredValue, nil
	}

	stored, err := repo.GetByKey(ctx, key)
	if err != nil {
		return "", err
	}
	if stored != nil && strings.TrimSpace(stored.Value) != "" {
		return stored.Value, nil
	}

	generated, err := security.GenerateSecret(size)
	if err != nil {
		return "", err
	}
	if err := repo.Upsert(ctx, &model.SystemConfig{Key: key, Value: generated, Encrypted: false}); err != nil {
		return "", err
	}
	return generated, nil
}
