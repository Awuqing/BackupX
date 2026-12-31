package service

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/security"
)

func newFactorAccount(t *testing.T) (*AuthService, *model.User, string, *fakeAuditRepo) {
	t.Helper()
	svc, users := newTestAuthService()
	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Setup(t.Context(), SetupInput{Username: "factoruser", DisplayName: "Test", Password: password}); err != nil {
		t.Fatal(err)
	}
	logs := newFakeAuditRepo()
	audit := NewAuditService(logs)
	audit.async = func(work func(context.Context)) bool {
		work(t.Context())
		select {
		case <-logs.created:
		default:
			t.Fatal("audit record missing")
		}
		return true
	}
	svc.SetAuditService(audit)
	return svc, users.users[0], password, logs
}

func requireFactorAudit(t *testing.T, logs *fakeAuditRepo, actions ...string) {
	t.Helper()
	var got []string
	for _, entry := range logs.logs {
		if entry.Category == "auth" {
			got = append(got, entry.Action)
		}
	}
	if !slices.Equal(got, actions) {
		t.Fatalf("auth audit = %v, want %v", got, actions)
	}
}

func TestAuthFactorOTPDeliveryAndLogin(t *testing.T) {
	for _, channel := range []string{"email", "sms"} {
		t.Run(channel, func(t *testing.T) {
			ctx := t.Context()
			svc, user, password, logs := newFactorAccount(t)
			_, notifications, sender, _, _, _ := newDashboardNotificationTestDeps(t)
			svc.SetNotificationService(notifications)
			endpoint := "https://sms.invalid/login"
			target := NotificationUpsertInput{Name: "login", Type: "webhook", Enabled: true, Config: map[string]any{"url": endpoint}}
			if channel == "email" {
				sender = &fakeNotifier{typeName: "email"}
				notifications.registry.Register(sender)
				endpoint = "mail.invalid:465"
				target.Type = "email"
				target.Config = map[string]any{"host": "mail.invalid", "port": 465, "to": "alerts@example.org"}
			}
			item, err := notifications.Create(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			if err := notifications.SetLoginOTP(ctx, item.ID, assignLoginOTP(item, endpoint, 0)); err != nil {
				t.Fatal(err)
			}

			enabled := true
			cfg := OTPConfigInput{CurrentPassword: password, Channel: channel, Enabled: &enabled}
			_, err = svc.ConfigureOutOfBandOTP(ctx, "1", cfg)
			if channel == "email" {
				requireAuthCode(t, err, "AUTH_EMAIL_INVALID")
				cfg.Email = " factor@example.org "
			} else {
				requireAuthCode(t, err, "AUTH_PHONE_INVALID")
				cfg.Phone = " 5550100 "
			}
			account, err := svc.ConfigureOutOfBandOTP(ctx, "1", cfg)
			if err != nil || !account.MFAEnabled {
				t.Fatalf("configure OTP: %v", err)
			}
			challenge := svc.loginChallenge(ctx, user)
			if challenge.DeliveryUnavailable || challenge.Email != (channel == "email") || challenge.SMS != (channel == "sms") {
				t.Fatalf("unexpected options: %+v", challenge)
			}
			input := LoginOTPInput{Username: user.Username, Password: password, Channel: channel}
			if err := svc.SendLoginOTP(ctx, input, "browser"); err != nil {
				t.Fatal(err)
			}
			if len(sender.messages) != 1 || sender.messages[0].Fields["purpose"] != "login_otp" || user.OutOfBandOTPCiphertext == "" {
				t.Fatal("expected one login message and a pending OTP")
			}
			message := sender.messages[0]
			code := regexp.MustCompile("[0-9]{6}").FindString(message.Body)
			if len(code) != security.LoginOTPDigits {
				t.Fatal("login message is missing its code")
			}
			if channel == "email" {
				if sender.lastConfig["to"] != "factor@example.org" {
					t.Fatal("wrong login recipient")
				}
			} else if message.Fields["phone"] != "5550100" || message.Fields["code"] != code {
				t.Fatal("wrong SMS recipient or code")
			}
			login := LoginInput{Username: user.Username, Password: password, TwoFactorCode: code, RememberDevice: true}
			session, err := svc.Login(ctx, login, "browser")
			if err != nil || session.Token == "" || session.TrustedDeviceToken == "" || user.OutOfBandOTPCiphertext != "" {
				t.Fatalf("login did not consume the OTP and remember the browser: %v", err)
			}
			enabled = false
			account, err = svc.ConfigureOutOfBandOTP(ctx, "1", cfg)
			if err != nil || account.MFAEnabled || user.TrustedDevices != "" {
				t.Fatalf("turning off the only factor should forget the browser: %v", err)
			}
			requireFactorAudit(t, logs, "otp_enable", "otp_send", "otp_used", "trusted_device_create", "login_success", "otp_disable")
		})
	}
}

func TestAuthFactorOTPUnavailableAndExpired(t *testing.T) {
	ctx := t.Context()
	svc, user, password, logs := newFactorAccount(t)
	user.EmailOTPEnabled, user.Email = true, "factor@example.org"
	request := LoginOTPInput{Username: user.Username, Password: password, Channel: "email"}
	if options := svc.loginChallenge(ctx, user); options.Email || !options.DeliveryUnavailable {
		t.Fatal("unconfigured email delivery was offered")
	}
	err := svc.SendLoginOTP(ctx, request, "browser")
	requireAuthCode(t, err, "AUTH_OTP_DELIVERY_FAILED")
	if user.OutOfBandOTPCiphertext != "" {
		t.Fatal("delivery failure left a pending code")
	}

	pending := pendingOutOfBandOTP{Channel: "email", ExpiresAt: time.Now().UTC().Add(-time.Minute)}
	user.OutOfBandOTPCiphertext, err = svc.twoFactorCipher.EncryptJSON(pending)
	if err != nil {
		t.Fatal(err)
	}
	used, err := svc.consumeOutOfBandOTP(ctx, user, "expired", "browser")
	if err != nil || used || user.OutOfBandOTPCiphertext != "" {
		t.Fatalf("expired code was not discarded: %v", err)
	}
	requireFactorAudit(t, logs)
}

func TestAuthFactorLastRecoveryCodeAndExpiredDevice(t *testing.T) {
	ctx := t.Context()
	svc, user, password, logs := newFactorAccount(t)
	if _, err := svc.PrepareTwoFactor(ctx, "1", TwoFactorSetupInput{CurrentPassword: password}); err != nil {
		t.Fatal(err)
	}
	// Seed an enrolled account with only its last recovery code left.
	user.TwoFactorEnabled = true
	codes, err := security.GenerateRecoveryCodes(1)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := security.HashPassword(security.NormalizeRecoveryCode(codes[0]))
	if err != nil {
		t.Fatal(err)
	}
	user.TwoFactorRecoveryCodeHashes, err = encodeRecoveryCodeHashes([]string{hash})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.RegenerateRecoveryCodes(ctx, "1", RegenerateRecoveryCodesInput{CurrentPassword: password, Code: "incomplete"})
	requireAuthCode(t, err, "AUTH_2FA_INVALID")
	if recoveryCodeRemainingCount(user) != 1 {
		t.Fatal("unconfirmed regeneration replaced the existing recovery code")
	}

	token, _, err := svc.issueTrustedDevice(ctx, user, "browser", "client")
	if err != nil {
		t.Fatal(err)
	}
	devices, err := parseTrustedDevices(user.TrustedDevices)
	if err != nil || len(devices) != 1 {
		t.Fatalf("remember browser: %v", err)
	}
	devices[0].ExpiresAt = time.Now().UTC().Add(-time.Minute)
	user.TrustedDevices, err = encodeTrustedDevices(devices)
	if err != nil {
		t.Fatal(err)
	}

	login := LoginInput{Username: user.Username, Password: password, TrustedDeviceToken: token}
	_, err = svc.Login(ctx, login, "client")
	requireAuthCode(t, err, "AUTH_2FA_REQUIRED")
	if user.TrustedDevices != "" {
		t.Fatal("expired browser was retained")
	}
	login.TwoFactorCode = strings.ToLower(strings.ReplaceAll(codes[0], "-", " "))
	session, err := svc.Login(ctx, login, "client")
	if err != nil || session.User.TwoFactorRecoveryCodesRemaining != 0 || !session.User.TwoFactorEnabled || user.TwoFactorRecoveryCodeHashes != "" {
		t.Fatalf("last recovery code should be consumed without disabling TOTP: %v", err)
	}
	_, err = svc.Login(ctx, login, "client")
	requireAuthCode(t, err, "AUTH_2FA_INVALID")
	requireFactorAudit(t, logs, "two_factor_setup", "trusted_device_create", "two_factor_required", "two_factor_recovery_code_used", "login_success", "login_failed")
}

func TestAuthFactorAccountDeactivatedDuringSetup(t *testing.T) {
	ctx := t.Context()
	svc, user, password, logs := newFactorAccount(t)
	user.Disabled = true
	login := LoginInput{Username: user.Username, Password: password}
	_, err := svc.Login(ctx, login, "browser")
	requireAuthCode(t, err, "AUTH_USER_DISABLED")
	err = svc.SendLoginOTP(ctx, LoginOTPInput{Username: user.Username, Password: password, Channel: "email"}, "browser")
	requireAuthCode(t, err, "AUTH_INVALID_CREDENTIALS")

	if err := svc.users.Delete(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Login(ctx, login, "browser")
	requireAuthCode(t, err, "AUTH_INVALID_CREDENTIALS")

	// Settings forms may still be open when the account is removed.
	const missing = "AUTH_USER_NOT_FOUND"
	_, err = svc.GetCurrentUser(ctx, "1")
	requireAuthCode(t, err, missing)
	err = svc.ChangePassword(ctx, "1", ChangePasswordInput{OldPassword: password})
	requireAuthCode(t, err, missing)
	_, err = svc.PrepareTwoFactor(ctx, "1", TwoFactorSetupInput{CurrentPassword: password})
	requireAuthCode(t, err, missing)
	_, err = svc.EnableTwoFactor(ctx, "1", EnableTwoFactorInput{})
	requireAuthCode(t, err, missing)
	_, err = svc.DisableTwoFactor(ctx, "1", DisableTwoFactorInput{CurrentPassword: password})
	requireAuthCode(t, err, missing)
	_, err = svc.RegenerateRecoveryCodes(ctx, "1", RegenerateRecoveryCodesInput{CurrentPassword: password})
	requireAuthCode(t, err, missing)
	_, err = svc.ConfigureOutOfBandOTP(ctx, "1", OTPConfigInput{CurrentPassword: password})
	requireAuthCode(t, err, missing)
	_, err = svc.ListTrustedDevices(ctx, "1", "")
	requireAuthCode(t, err, missing)
	_, err = svc.RevokeTrustedDevice(ctx, "1", "browser", "", TrustedDeviceRevokeInput{CurrentPassword: password})
	requireAuthCode(t, err, missing)
	_, err = svc.ListWebAuthnCredentials(ctx, "1")
	requireAuthCode(t, err, missing)
	_, err = svc.BeginWebAuthnRegistration(ctx, "1", WebAuthnRegistrationOptionsInput{CurrentPassword: password}, WebAuthnRequestContext{})
	requireAuthCode(t, err, missing)
	_, err = svc.FinishWebAuthnRegistration(ctx, "1", WebAuthnRegistrationFinishInput{})
	requireAuthCode(t, err, missing)
	_, err = svc.DeleteWebAuthnCredential(ctx, "1", "browser", WebAuthnCredentialDeleteInput{})
	requireAuthCode(t, err, missing)
	requireFactorAudit(t, logs, "login_rejected", "login_failed")
}

// Database reads return a detached record, so an unsuccessful update cannot
// change the account through a shared pointer in the in-memory repository.
type factorUpdateFailure struct {
	repository.UserRepository
	err error
}

func (r *factorUpdateFailure) FindByID(ctx context.Context, id uint) (*model.User, error) {
	user, err := r.UserRepository.FindByID(ctx, id)
	if err != nil || user == nil {
		return nil, err
	}
	detached := *user
	return &detached, nil
}

func (r *factorUpdateFailure) Update(context.Context, *model.User) error {
	return r.err
}

func TestAuthFactorSettingsSaveConflict(t *testing.T) {
	ctx := t.Context()
	svc, user, password, logs := newFactorAccount(t)
	user.EmailOTPEnabled, user.Email = true, "factor@example.org"
	store := &factorUpdateFailure{UserRepository: svc.users, err: repository.ErrUserChanged}
	svc.users = store
	enabled := false
	disable := OTPConfigInput{Channel: "email", Enabled: &enabled, CurrentPassword: password}
	_, err := svc.ConfigureOutOfBandOTP(ctx, "1", disable)
	requireAuthCode(t, err, "AUTH_OTP_CHANGED")
	store.err = context.DeadlineExceeded
	_, err = svc.ConfigureOutOfBandOTP(ctx, "1", disable)
	requireAuthCode(t, err, "AUTH_OTP_CONFIG_FAILED")
	_, err = svc.PrepareTwoFactor(ctx, "1", TwoFactorSetupInput{CurrentPassword: password})
	requireAuthCode(t, err, "AUTH_2FA_SAVE_FAILED")
	if !user.EmailOTPEnabled || user.TwoFactorSecretCiphertext != "" {
		t.Fatal("failed update changed the saved factors")
	}
	requireFactorAudit(t, logs)
}

func TestAuthFactorSavedStateUnreadable(t *testing.T) {
	ctx := t.Context()
	svc, user, password, logs := newFactorAccount(t)
	user.EmailOTPEnabled = true
	user.TrustedDevices = "["
	_, err := svc.ListTrustedDevices(ctx, "1", "")
	requireAuthCode(t, err, "AUTH_TRUSTED_DEVICE_INVALID")
	_, err = svc.RevokeTrustedDevice(ctx, "1", "browser", "", TrustedDeviceRevokeInput{CurrentPassword: password})
	requireAuthCode(t, err, "AUTH_TRUSTED_DEVICE_INVALID")
	_, err = svc.Login(ctx, LoginInput{Username: user.Username, Password: password, TrustedDeviceToken: "browser"}, "client")
	requireAuthCode(t, err, "AUTH_TRUSTED_DEVICE_INVALID")
	if user.TrustedDevices != "[" {
		t.Fatal("device error overwrote stored data")
	}

	user.TwoFactorEnabled = true
	user.TwoFactorSecretCiphertext = "unavailable"
	_, err = svc.RegenerateRecoveryCodes(ctx, "1", RegenerateRecoveryCodesInput{CurrentPassword: password})
	requireAuthCode(t, err, "AUTH_2FA_SECRET_INVALID")
	_, err = svc.DisableTwoFactor(ctx, "1", DisableTwoFactorInput{CurrentPassword: password})
	requireAuthCode(t, err, "AUTH_2FA_SECRET_INVALID")
	if !user.TwoFactorEnabled || user.TwoFactorSecretCiphertext != "unavailable" {
		t.Fatal("TOTP error disabled the factor or lost the saved state")
	}
	requireFactorAudit(t, logs)
}
