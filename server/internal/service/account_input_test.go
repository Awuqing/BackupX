package service

import (
	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"strings"
	"testing"
)

func TestAccountInputIsCheckedAfterTrimmingWithoutChangingPassword(t *testing.T) {
	ctx := t.Context()
	for _, input := range []SetupInput{
		{Username: " ab ", DisplayName: "Admin", Password: "test-password"},
		{Username: "admin", DisplayName: "  ", Password: "test-password"},
		{Username: "admin", DisplayName: "Admin", Password: "        "},
		{Username: "admin", DisplayName: "Admin", Password: strings.Repeat("字", 25)},
	} {
		auth, users := newTestAuthService()
		if _, err := auth.Setup(ctx, input); err == nil || len(users.users) > 0 {
			t.Fatal("accepted invalid setup")
		} else if e, ok := err.(*apperror.AppError); !ok || e.Status != 400 {
			t.Fatalf("setup error: %v", err)
		}
		svc := NewUserService(users)
		args := UserUpsertInput{Username: input.Username, DisplayName: input.DisplayName, Password: input.Password, Role: "operator"}
		if _, err := svc.Create(ctx, args); err == nil || len(users.users) > 0 {
			t.Fatal("accepted invalid creation")
		}
		users.users = []*model.User{{ID: 1, Username: "ops", DisplayName: "Ops", Role: "operator"}}
		if _, err := svc.Update(ctx, 1, args); err == nil || users.users[0].Username != "ops" {
			t.Fatal("accepted invalid update")
		}
	}
	if err := validateAccountInput(" 业务组 ", "业务", " example ", true); err != nil {
		t.Fatal(err)
	}
	if err := validateAccountInput("admin", "Admin", "", false); err != nil {
		t.Fatal(err)
	}
}
