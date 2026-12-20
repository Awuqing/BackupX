package service

import (
	"context"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/security"
)

func TestUserServiceKeepsEnabledAdmin(t *testing.T) {
	ctx := t.Context()
	users := &fakeUserRepository{users: []*model.User{
		{ID: 1, Username: "admin", Role: "admin"}, {ID: 2, Username: "former", Role: "admin", Disabled: true},
	}}
	svc := NewUserService(users)
	for _, input := range []UserUpsertInput{{Username: "admin", DisplayName: "Admin", Role: "admin", Disabled: true}, {Username: "admin", DisplayName: "Admin", Role: "operator"}} {
		if _, err := svc.Update(ctx, 1, input); err == nil {
			t.Fatal("removed the only active admin")
		}
	}
	if err := svc.Delete(ctx, 1); err == nil {
		t.Fatal("deleted the only active admin")
	}
	if err := svc.Delete(ctx, 2); err != nil {
		t.Fatalf("disabled account: %v", err)
	}
}

func TestRevokeSessionsPreservesFactors(t *testing.T) {
	user := &model.User{ID: 2, Username: "operator", Role: "operator", PasswordHash: "fixture", TrustedDevices: "pending", WebAuthnChallengeCiphertext: "pending", OutOfBandOTPCiphertext: "pending", TwoFactorEnabled: true, TwoFactorSecretCiphertext: "secret-fixture", EmailOTPEnabled: true}
	s := NewUserService(&fakeUserRepository{users: []*model.User{user}})
	updated, err := s.RevokeSessions(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.MFAEnabled || !updated.TwoFactorEnabled || !updated.EmailOTPEnabled || user.PasswordHash != "fixture" || user.TwoFactorSecretCiphertext != "secret-fixture" {
		t.Fatal("changed configured login factors")
	}
	if user.SessionVersion != 1 || user.TrustedDevices != "" || user.WebAuthnChallengeCiphertext != "" || user.OutOfBandOTPCiphertext != "" {
		t.Fatal("left login state behind")
	}
}

func TestUserServiceRevokesSessionsOnIdentityChanges(t *testing.T) {
	ctx := t.Context()
	user := &model.User{ID: 2, Username: "operator", Role: "operator"}
	s := NewUserService(&fakeUserRepository{users: []*model.User{user}})
	input := UserUpsertInput{Username: user.Username, DisplayName: "New label", Role: user.Role}
	for version, change := range []func(){func() {}, func() { input.Role = "viewer" }, func() { input.Disabled = true }, func() { input.Disabled = false }, func() { input.Username = "reviewer" }} {
		change()
		if _, err := s.Update(ctx, 2, input); err != nil {
			t.Fatal(err)
		}
		if user.SessionVersion != uint64(version) {
			t.Fatalf("expected revision %d, got %d", version, user.SessionVersion)
		}
	}
	if _, err := s.ResetTwoFactor(ctx, 2); err != nil || user.SessionVersion != 5 {
		t.Fatalf("reset MFA: %d %v", user.SessionVersion, err)
	}
}

func TestUserServiceUpdatePasswordClearsTrustedDeviceState(t *testing.T) {
	hash, err := security.HashPassword("old-password")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	repo := &fakeUserRepository{users: []*model.User{{
		ID:                          1,
		Username:                    "admin",
		PasswordHash:                hash,
		DisplayName:                 "Admin",
		Email:                       "admin@example.com",
		Role:                        model.UserRoleAdmin,
		TwoFactorEnabled:            true,
		TrustedDevices:              `[{"id":"device"}]`,
		OutOfBandOTPCiphertext:      "pending",
		WebAuthnChallengeCiphertext: "challenge",
	}}}
	svc := NewUserService(repo)

	if _, err := svc.Update(context.Background(), 1, UserUpsertInput{
		Username:    "admin",
		Password:    "new-password",
		DisplayName: "Admin",
		Email:       "admin@example.com",
		Role:        model.UserRoleAdmin,
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	updated := repo.users[0]
	if updated.SessionVersion != 1 {
		t.Fatal("password change did not revoke previous sessions")
	}
	if security.ComparePassword(updated.PasswordHash, "new-password") != nil {
		t.Fatalf("expected password hash to be updated")
	}
	if updated.TrustedDevices != "" || updated.OutOfBandOTPCiphertext != "" || updated.WebAuthnChallengeCiphertext != "" {
		t.Fatalf("expected password update to clear trusted device state, got trusted=%q otp=%q challenge=%q", updated.TrustedDevices, updated.OutOfBandOTPCiphertext, updated.WebAuthnChallengeCiphertext)
	}
}

func TestUserServiceUpdateContactClearsUnavailableOTP(t *testing.T) {
	hash, err := security.HashPassword("password-123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	repo := &fakeUserRepository{users: []*model.User{{
		ID:                     1,
		Username:               "admin",
		PasswordHash:           hash,
		DisplayName:            "Admin",
		Email:                  "admin@example.com",
		Phone:                  "+15550000000",
		Role:                   model.UserRoleAdmin,
		EmailOTPEnabled:        true,
		SMSOTPEnabled:          true,
		TrustedDevices:         `[{"id":"device"}]`,
		OutOfBandOTPCiphertext: "pending",
	}}}
	svc := NewUserService(repo)

	summary, err := svc.Update(context.Background(), 1, UserUpsertInput{
		Username:    "admin",
		DisplayName: "Admin",
		Role:        model.UserRoleAdmin,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	updated := repo.users[0]
	if updated.EmailOTPEnabled || updated.SMSOTPEnabled || summary.MFAEnabled {
		t.Fatalf("expected unavailable OTP channels to be disabled")
	}
	if updated.TrustedDevices != "" || updated.OutOfBandOTPCiphertext != "" || updated.WebAuthnChallengeCiphertext != "" {
		t.Fatalf("expected last MFA removal to clear temporary state")
	}
}

func TestUserServiceUpdateContactChangeClearsPendingOTP(t *testing.T) {
	hash, err := security.HashPassword("password-123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	repo := &fakeUserRepository{users: []*model.User{{
		ID:                     1,
		Username:               "admin",
		PasswordHash:           hash,
		DisplayName:            "Admin",
		Email:                  "old@example.com",
		Role:                   model.UserRoleAdmin,
		EmailOTPEnabled:        true,
		OutOfBandOTPCiphertext: "pending",
	}}}
	svc := NewUserService(repo)

	summary, err := svc.Update(context.Background(), 1, UserUpsertInput{
		Username:    "admin",
		DisplayName: "Admin",
		Email:       "new@example.com",
		Role:        model.UserRoleAdmin,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	updated := repo.users[0]
	if updated.Email != "new@example.com" || summary.Email != "new@example.com" {
		t.Fatalf("expected email to be updated")
	}
	if !updated.EmailOTPEnabled {
		t.Fatalf("expected email OTP to remain enabled")
	}
	if updated.OutOfBandOTPCiphertext != "" {
		t.Fatalf("expected contact change to clear pending OTP")
	}
}

func TestAccountEditorRejectsMultipleLoginCodeRecipients(t *testing.T) {
	user := &model.User{ID: 2, Username: "staff", DisplayName: "Team", Role: model.UserRoleOperator, EmailOTPEnabled: true, SMSOTPEnabled: true, Phone: "5550100", Email: "test@example.org"}
	svc := NewUserService(&fakeUserRepository{users: []*model.User{user}})
	input := UserUpsertInput{Username: user.Username, DisplayName: user.DisplayName, Role: user.Role, Phone: user.Phone, Email: user.Email + ",a@example.org"}
	if _, err := svc.Update(t.Context(), user.ID, input); err == nil {
		t.Fatal("accepted mailbox list")
	}
	input.Email = "test@example.org"
	input.Phone = "5550100;5550101"
	if _, err := svc.Update(t.Context(), user.ID, input); err == nil {
		t.Fatal("accepted multiple numbers")
	}
	if user.Phone != "5550100" || user.Email != "test@example.org" {
		t.Fatal("failed change modified the account")
	}
}
