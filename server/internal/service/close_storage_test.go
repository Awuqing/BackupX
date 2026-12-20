package service

import (
	"context"
	"sync/atomic"
	"testing"

	"backupx/server/internal/storage"
	"backupx/server/internal/storage/rclone"
)

type trackedLocalFactory struct {
	storage.ProviderFactory
	opened atomic.Int32
	closed atomic.Int32
}

func trackLocalProviders(registry *storage.Registry) *trackedLocalFactory {
	factory := &trackedLocalFactory{ProviderFactory: rclone.NewLocalDiskFactory()}
	registry.Register(factory)
	return factory
}

func (f *trackedLocalFactory) New(ctx context.Context, cfg map[string]any) (storage.StorageProvider, error) {
	provider, err := f.ProviderFactory.New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	f.opened.Add(1)
	return &trackedLocalProvider{StorageProvider: provider, factory: f}, nil
}

type trackedLocalProvider struct {
	storage.StorageProvider
	factory *trackedLocalFactory
}

func (p *trackedLocalProvider) Shutdown(ctx context.Context) error {
	p.factory.closed.Add(1)
	return storage.CloseProvider(ctx, p.StorageProvider)
}

func (f *trackedLocalFactory) checkReleased(t *testing.T, want int32) {
	t.Helper()
	if f.opened.Load() != want || f.closed.Load() != want {
		t.Fatalf("providers opened=%d closed=%d want=%d", f.opened.Load(), f.closed.Load(), want)
	}
}
