package service

import (
	"context"

	"backupx/server/internal/backup"
	"backupx/server/internal/storage"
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

func closeExecutionStorage(ctx context.Context, provider storage.StorageProvider, logger *backup.ExecutionLogger) {
	if err := storage.CloseProvider(ctx, provider); err != nil {
		logger.Warnf("释放存储连接失败：%v", err)
	}
}

func (s *BackupExecutionService) closeProviders(ctx context.Context, providers map[uint]storage.StorageProvider) {
	for _, provider := range providers {
		closeStorage(ctx, provider, s.logger)
	}
}
