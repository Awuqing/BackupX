package service

import (
	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"backupx/server/internal/storage/codec"
	"context"
	"testing"
)

type readOnlyConfig struct {
	fakeSystemConfigRepository
	stored *model.SystemConfig
}

func (r *readOnlyConfig) GetByKey(_ context.Context, key string) (*model.SystemConfig, error) {
	if key != encryptionKeyKey {
		panic("unexpected setting")
	}
	return r.stored, nil
}
func (r *readOnlyConfig) Upsert(context.Context, *model.SystemConfig) error {
	panic("offline maintenance modified security settings")
}

func TestExistingConfigCipherNeverInitializesSecrets(t *testing.T) {
	repo := &readOnlyConfig{}
	if _, err := ExistingConfigCipher(t.Context(), config.SecurityConfig{}, repo); err == nil {
		t.Fatal("initialized a missing key")
	}
	repo.stored = &model.SystemConfig{Value: "stored-fixture"}
	for _, configured := range []string{"", "configured-fixture"} {
		cipher, err := ExistingConfigCipher(t.Context(), config.SecurityConfig{EncryptionKey: configured}, repo)
		if err != nil {
			t.Fatal(err)
		}
		want := configured
		if want == "" {
			want = repo.stored.Value
		}
		data, err := codec.NewConfigCipher(want).EncryptJSON("example")
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if err := cipher.DecryptJSON(data, &got); err != nil || got != "example" {
			t.Fatal("inconsistent configuration priority")
		}
	}
}
