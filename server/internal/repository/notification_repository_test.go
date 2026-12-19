package repository

import (
	"errors"
	"testing"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

func TestNotificationKeepsExplicitFlagsAndDeletedState(t *testing.T) {
	repo := NewNotificationRepository(newStorageTestRepository(t).db)
	ctx := t.Context()
	for _, enabled := range []bool{false, true} {
		for _, failure := range []bool{false, true} {
			item := &model.Notification{Name: "alerts", Type: "webhook", ConfigCiphertext: "fixture", Enabled: enabled, OnFailure: failure}
			if err := repo.Create(ctx, item); err != nil {
				t.Fatal(err)
			}
			got, err := repo.FindByID(ctx, item.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || got.Enabled != enabled || got.OnFailure != failure || item.Enabled != enabled || item.OnFailure != failure {
				t.Fatalf("flags changed after create: desired enabled=%v failure=%v", enabled, failure)
			}
			if err := repo.Delete(ctx, item.ID); err != nil {
				t.Fatal(err)
			}
			if err := repo.Update(ctx, item); !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("stale notification update: %v", err)
			}
		}
	}
}
