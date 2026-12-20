package service

import (
	"backupx/server/internal/storage"
	"context"
	"go.uber.org/zap"
)

// 已完成的存储操作不因连接池回收失败而变更结果。日志仅保留脱敏后的错误。
func closeStorage(ctx context.Context, provider storage.StorageProvider, logger *zap.Logger) {
	if err := storage.CloseProvider(ctx, provider); err != nil {
		if logger == nil {
			logger = zap.L()
		}
		logger.Warn("close storage provider failed", zap.String("provider", provider.Type()), zap.Error(err))
	}
}
