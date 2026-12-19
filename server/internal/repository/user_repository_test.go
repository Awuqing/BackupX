package repository

import (
	"errors"
	"testing"

	"backupx/server/internal/model"
)

func TestOnlyFirstInitializationCreatesAnAdministrator(t *testing.T) {
	db := newTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	first := &model.User{Username: "alpha", DisplayName: "Alpha", PasswordHash: "test-hash"}
	created, err := NewUserRepository(db).CreateInitialAdmin(t.Context(), first)
	if err != nil || !created || first.ID == 0 || first.Username != "alpha" || first.Role != model.UserRoleAdmin || first.UpdatedAt.IsZero() {
		t.Fatalf("initial account: %v %v", created, err)
	}
	second := &model.User{Username: "bravo", DisplayName: "Bravo", PasswordHash: "other-hash"}
	if created, err := NewUserRepository(db).CreateInitialAdmin(t.Context(), second); err != nil || created || second.ID != 0 {
		t.Fatalf("second initialization: %v %v", created, err)
	}
}

func TestConcurrentAdminChanges(t *testing.T) {
	db := newTestDB(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	repo := NewUserRepository(db)
	ctx := t.Context()
	a := &model.User{Username: "alpha", Role: "admin"}
	b := &model.User{Username: "beta", Role: "admin"}
	for _, user := range []*model.User{a, b} {
		if err := repo.Create(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	staleA, staleB := *a, *b
	a.Disabled = true
	results := make(chan error, 2)
	go func() { results <- repo.Update(ctx, a) }()
	go func() { results <- repo.Delete(ctx, b.ID) }()
	first, second := <-results, <-results
	if (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), ErrUserChanged) {
		t.Fatalf("expected one accepted operation: %v %v", first, second)
	}
	count, err := repo.CountByRole(ctx, "admin")
	if err != nil || count != 1 {
		t.Fatalf("admins %d: %v", count, err)
	}
	if firstRow, err := repo.FindByID(ctx, a.ID); err != nil {
		t.Fatal(err)
	} else if firstRow.Disabled {
		if err := repo.Update(ctx, &staleA); !errors.Is(err, ErrUserChanged) {
			t.Fatalf("re-enabled disabled account with stale data: %v", err)
		}
	} else if err := repo.Update(ctx, &staleB); !errors.Is(err, ErrUserChanged) {
		t.Fatalf("revived deleted account: %v", err)
	}
}
