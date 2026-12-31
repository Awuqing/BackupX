package storage

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

type invalidStorageFactory struct{ fakeFactory }

func (invalidStorageFactory) Type() ProviderType { return ProviderTypeS3 }
func (invalidStorageFactory) New(_ context.Context, cfg map[string]any) (StorageProvider, error) {
	if cfg == nil {
		panic("nil factory config")
	}
	return nil, errors.New("invalid storage options")
}

func TestStorageRegistryDiscoveryAndFailure(t *testing.T) {
	var registry Registry
	registry.Register(nil)
	registry.Register(invalidStorageFactory{})
	registry.Register(fakeFactory{})
	types := registry.Types()
	if !slices.Equal(types, []string{ProviderTypeLocalDisk, ProviderTypeS3}) {
		t.Fatalf("types %v", types)
	}
	types[0] = "invalid"
	if registry.Types()[0] != ProviderTypeLocalDisk || !slices.Equal(registry.SensitiveFields(ProviderTypeLocalDisk), []string{"secret"}) || registry.SensitiveFields("unknown") != nil {
		t.Fatal("unexpected registry metadata")
	}
	if p, err := registry.Create(t.Context(), ProviderTypeS3, nil); err == nil || p != nil {
		t.Fatalf("factory error: %v, %v", p, err)
	}
}

func TestStorageConfigRawAndMapAgree(t *testing.T) {
	input := map[string]any{"basePath": "directory", "masterRelay": true}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	want, err := DecodeConfig[LocalDiskConfig](input)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeRawConfig[LocalDiskConfig](raw)
	if err != nil || got != want || !got.MasterRelay {
		t.Fatalf("config %+v, %v", got, err)
	}
	if _, err := DecodeRawConfig[LocalDiskConfig](json.RawMessage("{")); err == nil {
		t.Fatal("accepted incomplete JSON")
	}
	for _, bad := range []any{true, make(chan int)} {
		if _, err := DecodeConfig[LocalDiskConfig](map[string]any{"basePath": bad}); err == nil {
			t.Fatalf("accepted %T basePath", bad)
		}
	}
}
