package repository

import (
	"testing"

	"backupx/server/internal/model"
)

func TestSystemConfigBatchIsAtomic(t *testing.T) {
	db := newTestDB(t)
	if err := db.AutoMigrate(&model.SystemConfig{}); err != nil {
		t.Fatal(err)
	}
	store := NewSystemConfigRepository(db)
	ctx := t.Context()
	if err := store.Upsert(ctx, &model.SystemConfig{Key: "endpoint", Value: "before"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER reject_settings BEFORE INSERT ON system_configs WHEN NEW.value = 'invalid' BEGIN SELECT RAISE(ABORT, 'invalid'); END").Error; err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertMany(ctx, []model.SystemConfig{{Key: "endpoint", Value: "after", Encrypted: true}, {Key: "credential", Value: "invalid"}}); err == nil {
		t.Fatal("expected rejected batch")
	}
	keys := []string{"endpoint", "credential"}
	items, err := store.ListByKeys(ctx, keys)
	if err != nil || len(items) != 1 || items[0].Value != "before" || items[0].Encrypted {
		t.Fatalf("partial change on failure: %#v %v", items, err)
	}
	if err := store.UpsertMany(ctx, []model.SystemConfig{{Key: "endpoint", Value: "after", Encrypted: true}, {Key: "credential", Value: "next", Encrypted: true}}); err != nil {
		t.Fatal(err)
	}
	items, err = store.ListByKeys(ctx, keys)
	if err != nil || len(items) != 2 || items[0].Value != "next" || items[1].Value != "after" || !items[0].Encrypted || !items[1].Encrypted {
		t.Fatalf("unexpected final values: %#v %v", items, err)
	}
}
