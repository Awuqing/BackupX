package http

import (
	"strings"
	"testing"

	"backupx/server/internal/security"
	"backupx/server/internal/service"
)

func TestAuthHTTPFormValidation(t *testing.T) {
	router, _ := newTestHTTPRouter(t)
	var status struct {
		Initialized bool `json:"initialized"`
	}
	authJSON(t, router, "", "GET", "/setup/status", nil, 200, "OK", &status)
	if status.Initialized {
		t.Fatal("fresh installation already initialized")
	}
	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	setup := service.SetupInput{Username: "admin", DisplayName: "Test Admin", Password: password}
	var session service.AuthPayload
	authJSON(t, router, "", "POST", "/setup", setup, 200, "OK", &session)
	authJSON(t, router, "", "GET", "/setup/status", nil, 200, "OK", &status)
	if !status.Initialized {
		t.Fatal("missing setup status after creating an administrator")
	}
	authJSON(t, router, "", "POST", "/setup", setup, 409, "AUTH_SETUP_DISABLED", nil)
	token := session.Token
	// Sending a scalar instead of a form should consistently produce a JSON client error.
	for _, tc := range []struct{ method, route, code string }{
		{"POST", "/setup", "AUTH_SETUP_INVALID"},
		{"POST", "/login", "AUTH_LOGIN_INVALID"},
		{"PUT", "/password", "AUTH_PASSWORD_INVALID"},
		{"POST", "/2fa/setup", "AUTH_2FA_INVALID"},
		{"POST", "/2fa/enable", "AUTH_2FA_INVALID"},
		{"DELETE", "/2fa", "AUTH_2FA_INVALID"},
		{"POST", "/2fa/recovery-codes", "AUTH_2FA_INVALID"},
		{"PUT", "/otp/config", "AUTH_OTP_INVALID"},
		{"POST", "/otp/send", "AUTH_OTP_INVALID"},
		{"POST", "/webauthn/register/options", "AUTH_WEBAUTHN_INVALID"},
		{"POST", "/webauthn/register/finish", "AUTH_WEBAUTHN_INVALID"},
		{"POST", "/webauthn/login/options", "AUTH_WEBAUTHN_INVALID"},
		{"DELETE", "/webauthn/credentials/absent", "AUTH_WEBAUTHN_INVALID"},
		{"DELETE", "/trusted-devices/absent", "AUTH_TRUSTED_DEVICE_INVALID"},
	} {
		t.Run(tc.method+tc.route, func(t *testing.T) {
			authJSON(t, router, token, tc.method, tc.route, "not a form", 400, tc.code, nil)
		})
	}

	// No OTP delivery channel is configured on this instance. No message is sent.
	authJSON(t, router, "", "POST", "/otp/send", service.LoginOTPInput{Username: setup.Username, Password: password, Channel: "email"}, 400, "AUTH_MFA_NOT_ENABLED", nil)
	enabled := true
	config := service.OTPConfigInput{CurrentPassword: password, Channel: "sms", Enabled: &enabled}
	authJSON(t, router, token, "PUT", "/otp/config", config, 409, "AUTH_OTP_UNAVAILABLE", nil)
	enabled = false
	var profile service.UserOutput
	rec := authJSON(t, router, token, "PUT", "/otp/config", config, 200, "OK", &profile)
	cookie := findCookie(rec.Result().Cookies(), trustedDeviceCookieName)
	if profile.MFAEnabled || cookie == nil || cookie.MaxAge >= 0 {
		t.Fatal("expected disabled OTP and cleared trusted-device cookie")
	}

	current := service.TwoFactorSetupInput{CurrentPassword: password}
	authJSON(t, router, token, "DELETE", "/trusted-devices/absent", current, 404, "AUTH_TRUSTED_DEVICE_NOT_FOUND", nil)
	authJSON(t, router, "", "POST", "/webauthn/login/options", service.WebAuthnLoginOptionsInput{Username: setup.Username, Password: password}, 400, "AUTH_MFA_NOT_ENABLED", nil)
	authJSON(t, router, token, "DELETE", "/webauthn/credentials/absent", current, 404, "AUTH_WEBAUTHN_NOT_FOUND", nil)
	otp := service.DisableTwoFactorInput{CurrentPassword: password, Code: "000000"}
	authJSON(t, router, token, "POST", "/2fa/enable", otp, 400, "AUTH_2FA_NOT_PREPARED", nil)
	authJSON(t, router, token, "DELETE", "/2fa", otp, 400, "AUTH_2FA_NOT_ENABLED", nil)
	authJSON(t, router, token, "POST", "/2fa/recovery-codes", otp, 400, "AUTH_2FA_NOT_ENABLED", nil)

	var enrollment service.TwoFactorSetupOutput
	authJSON(t, router, token, "POST", "/2fa/setup", current, 200, "OK", &enrollment)
	if enrollment.Secret == "" || !strings.HasPrefix(enrollment.OTPAuthURL, "otpauth://totp/") || !strings.HasPrefix(enrollment.QRCodeDataURL, "data:image/png;base64,") || enrollment.TwoFactorConfirmed {
		t.Fatal("expected a pending authenticator enrollment")
	}
	authJSON(t, router, token, "GET", "/profile", nil, 200, "OK", &profile)
	if profile.Username != setup.Username || profile.TwoFactorEnabled {
		t.Fatal("unconfirmed setup must not enable TOTP")
	}
	next, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	rec = authJSON(t, router, token, "PUT", "/password", service.ChangePasswordInput{OldPassword: password, NewPassword: next}, 200, "OK", nil)
	cookie = findCookie(rec.Result().Cookies(), trustedDeviceCookieName)
	if cookie == nil || cookie.MaxAge >= 0 {
		t.Fatal("changing password must clear the trusted-device cookie")
	}
	var updated service.AuthPayload
	authJSON(t, router, "", "POST", "/login", service.LoginInput{Username: setup.Username, Password: next}, 200, "OK", &updated)
	var logout struct {
		LoggedOut bool `json:"loggedOut"`
	}
	authJSON(t, router, updated.Token, "POST", "/logout", nil, 200, "OK", &logout)
	if !logout.LoggedOut {
		t.Fatal("logout was not acknowledged")
	}
}
