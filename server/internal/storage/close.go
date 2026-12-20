package storage

import (
	"context"
	"time"
)

// CloseProvider 仅由客户端的创建方在最后一次使用后调用。短时探测即使被取消也要释放连接池。
func CloseProvider(ctx context.Context, provider StorageProvider) error {
	closer, ok := provider.(interface{ Shutdown(context.Context) error })
	if !ok {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return RedactError(closer.Shutdown(cleanup))
}
