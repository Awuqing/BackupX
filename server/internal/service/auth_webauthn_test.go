package service

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/security"
)

func requireAuthCode(t *testing.T, err error, code string) {
	t.Helper()
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.Code != code {
		t.Fatalf("expected %s, got %v", code, err)
	}
}

func TestAuthWebAuthnCancelledRegistrationAndExpiry(t *testing.T) {
	ctx := t.Context()
	svc, users := newTestAuthService()
	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	session, err := svc.Setup(ctx, SetupInput{Username: "testuser", DisplayName: "Test", Password: password})
	if err != nil {
		t.Fatal(err)
	}
	user := users.users[0]
	subject := strconv.Itoa(int(session.User.ID))
	options := WebAuthnRegistrationOptionsInput{CurrentPassword: password}
	request := WebAuthnRequestContext{RPID: "backup.test", Origin: "https://backup.test"}

	_, err = svc.FinishWebAuthnRegistration(ctx, subject, WebAuthnRegistrationFinishInput{})
	requireAuthCode(t, err, "AUTH_WEBAUTHN_CHALLENGE_MISSING")
	first, err := svc.BeginWebAuthnRegistration(ctx, subject, options, request)
	if err != nil {
		t.Fatal(err)
	}
	// Closing the browser's prompt does not send a finish request. A new attempt replaces it.
	second, err := svc.BeginWebAuthnRegistration(ctx, subject, options, request)
	if err != nil {
		t.Fatal(err)
	}
	state, err := svc.loadWebAuthnChallenge(user, "register")
	if err != nil || first.Challenge == second.Challenge || second.Challenge != state.Challenge || state.RPID != request.RPID || state.Origin != request.Origin || !state.ExpiresAt.After(time.Now()) {
		t.Fatalf("registration challenge did not refresh: %v", err)
	}
	_, err = svc.loadWebAuthnChallenge(user, "login")
	requireAuthCode(t, err, "AUTH_WEBAUTHN_CHALLENGE_INVALID")
	state.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	if err := svc.saveWebAuthnChallenge(ctx, user, *state); err != nil {
		t.Fatal(err)
	}
	_, err = svc.FinishWebAuthnRegistration(ctx, subject, WebAuthnRegistrationFinishInput{})
	requireAuthCode(t, err, "AUTH_WEBAUTHN_CHALLENGE_EXPIRED")
	if user.WebAuthnCredentials != "" || userMFAEnabled(user) {
		t.Fatal("cancelled or expired ceremony enrolled a passkey")
	}
	_, err = svc.BeginWebAuthnLogin(ctx, WebAuthnLoginOptionsInput{Username: user.Username, Password: password}, request, "test")
	requireAuthCode(t, err, "AUTH_MFA_NOT_ENABLED")
	// Only accounts with another factor enabled reach the passkey-specific check.
	user.TwoFactorEnabled = true
	_, err = svc.BeginWebAuthnLogin(ctx, WebAuthnLoginOptionsInput{Username: user.Username, Password: password}, request, "test")
	requireAuthCode(t, err, "AUTH_WEBAUTHN_NOT_ENABLED")
}

func TestAuthWebAuthnCredentialManagement(t *testing.T) {
	ctx := t.Context()
	svc, users := newTestAuthService()
	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	records := []WebAuthnCredentialRecord{
		{ID: "one", Name: "Desktop", CredentialID: "first", CreatedAt: "2026-01-01T00:00:00Z"},
		{ID: "two", Name: "Phone", CredentialID: "second", CreatedAt: "2026-01-02T00:00:00Z"},
	}
	encoded, err := encodeWebAuthnCredentials(records)
	if err != nil {
		t.Fatal(err)
	}
	user := &model.User{Username: "testuser", DisplayName: "Test", PasswordHash: hash, WebAuthnCredentials: encoded}
	if err := users.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	subject := strconv.Itoa(int(user.ID))
	request := WebAuthnRequestContext{RPID: "backup.test", Origin: "https://backup.test"}
	opts, err := svc.BeginWebAuthnRegistration(ctx, subject, WebAuthnRegistrationOptionsInput{CurrentPassword: password}, request)
	if err != nil || len(opts.ExcludeCredentials) != 2 || opts.ExcludeCredentials[1].ID != "second" {
		t.Fatalf("expected existing credentials excluded: %v", err)
	}
	login, err := svc.BeginWebAuthnLogin(ctx, WebAuthnLoginOptionsInput{Username: user.Username, Password: password}, request, "test")
	if err != nil || len(login.AllowCredentials) != 2 || login.AllowCredentials[0].ID != "first" {
		t.Fatalf("login options: %v", err)
	}
	state, err := svc.loadWebAuthnChallenge(user, "login")
	if err != nil {
		t.Fatal(err)
	}
	state.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	if err := svc.saveWebAuthnChallenge(ctx, user, *state); err != nil {
		t.Fatal(err)
	}
	err = svc.VerifyWebAuthnLogin(ctx, user, security.WebAuthnLoginAssertion{ID: "second"}, "test")
	requireAuthCode(t, err, "AUTH_WEBAUTHN_CHALLENGE_EXPIRED")

	input := WebAuthnCredentialDeleteInput{CurrentPassword: password}
	profile, err := svc.DeleteWebAuthnCredential(ctx, subject, " one ", input)
	if err != nil || !profile.MFAEnabled || profile.WebAuthnCredentialCount != 1 {
		t.Fatalf("remaining factor: %v", err)
	}
	items, err := svc.ListWebAuthnCredentials(ctx, subject)
	if err != nil || len(items) != 1 || items[0].ID != "two" || items[0].Name != "Phone" {
		t.Fatalf("remaining credentials: %v, %v", items, err)
	}
	_, err = svc.DeleteWebAuthnCredential(ctx, subject, "one", input)
	requireAuthCode(t, err, "AUTH_WEBAUTHN_NOT_FOUND")
	profile, err = svc.DeleteWebAuthnCredential(ctx, subject, "two", input)
	if err != nil || profile.MFAEnabled || user.WebAuthnChallengeCiphertext != "" {
		t.Fatalf("last factor cleanup: %v", err)
	}
}
