package service

import (
	"context"
	"testing"

	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
)

func TestStorageDetailsRedactDynamicAndLegacyOptions(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	s := NewStorageTargetService(svc.storageRepo, nil, storageRclone.NewDefaultRegistry(), svc.cipher)
	for _, tc := range []struct {
		kind string
		key  string
	}{
		{"sftp", "key_pem"}, {"rclone", "custom_credential"}, {"unknown_backend", "private_option"}, {"webdav", "Password"}, {"s3", "SecretAccessKey"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			item, err := svc.storageRepo.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			item.Type = tc.kind
			item.ConfigCiphertext, err = svc.cipher.EncryptJSON(map[string]any{tc.key: "private fixture"})
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.storageRepo.Update(ctx, item); err != nil {
				t.Fatal(err)
			}
			detail, err := s.Get(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			if value, ok := detail.Config[tc.key].(string); !ok || !codec.IsMaskedString(value) {
				t.Fatal("private option returned in storage details")
			}
		})
	}
}
