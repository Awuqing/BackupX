package storage

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// CloseProvider 仅由客户端的创建方在最后一次使用后调用。任务即使被取消也要释放连接池。
func CloseProvider(ctx context.Context, provider StorageProvider) error {
	closer, ok := provider.(interface{ Shutdown(context.Context) error })
	if !ok {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return RedactError(closer.Shutdown(cleanup))
}

type ownedDownload struct {
	io.Reader
	close func() error
}

func (r *ownedDownload) Close() error { return r.close() }

// OpenDownload 接管本次专用客户端。打开失败立即释放，成功则在读流关闭后再释放。
// 需要继续复用客户端的调用方应直接用 provider.Download，并自行管理客户端生命周期。
func OpenDownload(ctx context.Context, provider StorageProvider, key string) (io.ReadCloser, error) {
	reader, err := provider.Download(ctx, key)
	if err != nil {
		return nil, errors.Join(err, CloseProvider(ctx, provider))
	}
	return &ownedDownload{Reader: reader, close: sync.OnceValue(func() error {
		readErr := reader.Close()
		return errors.Join(readErr, CloseProvider(ctx, provider))
	})}, nil
}
