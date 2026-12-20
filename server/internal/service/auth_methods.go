package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"backupx/server/internal/model"
)

const (
	mfaChallengeTTL      = 5 * time.Minute
	trustedDeviceTTL     = 30 * 24 * time.Hour
	maxTrustedDeviceName = 128
	maxTrustedDevices    = 10
)

type WebAuthnCredentialRecord struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CredentialID string `json:"credentialId"`
	PublicKeyX   string `json:"publicKeyX"`
	PublicKeyY   string `json:"publicKeyY"`
	SignCount    uint32 `json:"signCount"`
	CreatedAt    string `json:"createdAt"`
	LastUsedAt   string `json:"lastUsedAt,omitempty"`
}

type WebAuthnCredentialOutput struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
}

type webAuthnChallengeState struct {
	Type      string    `json:"type"`
	Challenge string    `json:"challenge"`
	RPID      string    `json:"rpId"`
	Origin    string    `json:"origin"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type TrustedDeviceRecord struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	TokenHash  string    `json:"tokenHash"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	LastIP     string    `json:"lastIp"`
}

type TrustedDeviceOutput struct {
	Current    bool   `json:"current,omitempty"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt"`
	ExpiresAt  string `json:"expiresAt"`
	LastIP     string `json:"lastIp"`
}

type pendingOutOfBandOTP struct {
	Channel   string    `json:"channel"`
	CodeHash  string    `json:"codeHash"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// LoginChallenge 仅在密码校验通过后返回。只传可用方式，不携带账号资料、接收地址或凭据。
type LoginChallenge struct {
	TOTP                bool `json:"totp"`
	Passkey             bool `json:"passkey"`
	Email               bool `json:"email"`
	SMS                 bool `json:"sms"`
	DeliveryUnavailable bool `json:"deliveryUnavailable"`
}

func (*LoginChallenge) Error() string { return "additional sign-in verification required" }

func (s *AuthService) loginChallenge(ctx context.Context, user *model.User) *LoginChallenge {
	challenge := &LoginChallenge{TOTP: user.TwoFactorEnabled, Passkey: webAuthnCredentialCount(user) > 0}
	if s.notificationService != nil {
		if user.EmailOTPEnabled && validOTPEmail(user.Email) {
			_, err := s.notificationService.loginOTPConfig(ctx, "email")
			challenge.Email = err == nil
		}
		if user.SMSOTPEnabled && validOTPPhone(user.Phone) {
			_, err := s.notificationService.loginOTPConfig(ctx, "webhook")
			challenge.SMS = err == nil
		}
	}
	challenge.DeliveryUnavailable = (user.EmailOTPEnabled && !challenge.Email) || (user.SMSOTPEnabled && !challenge.SMS)
	return challenge
}

func userMFAEnabled(user *model.User) bool {
	if user == nil {
		return false
	}
	return user.TwoFactorEnabled ||
		strings.TrimSpace(user.WebAuthnCredentials) != "" ||
		user.EmailOTPEnabled ||
		user.SMSOTPEnabled
}

func clearTrustedDevicesIfMFAOff(user *model.User) {
	if user == nil || userMFAEnabled(user) {
		return
	}
	user.TrustedDevices = ""
	user.OutOfBandOTPCiphertext = ""
	user.WebAuthnChallengeCiphertext = ""
}

func parseWebAuthnCredentials(value string) ([]WebAuthnCredentialRecord, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var credentials []WebAuthnCredentialRecord
	if err := json.Unmarshal([]byte(value), &credentials); err != nil {
		return nil, err
	}
	return credentials, nil
}

func encodeWebAuthnCredentials(credentials []WebAuthnCredentialRecord) (string, error) {
	if len(credentials) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(credentials)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func webAuthnCredentialCount(user *model.User) int {
	if user == nil {
		return 0
	}
	credentials, err := parseWebAuthnCredentials(user.WebAuthnCredentials)
	if err != nil {
		return 0
	}
	return len(credentials)
}

func parseTrustedDevices(value string) ([]TrustedDeviceRecord, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var devices []TrustedDeviceRecord
	if err := json.Unmarshal([]byte(value), &devices); err != nil {
		return nil, err
	}
	return devices, nil
}

func encodeTrustedDevices(devices []TrustedDeviceRecord) (string, error) {
	if len(devices) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(devices)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func trustedDeviceCount(user *model.User) int {
	if user == nil {
		return 0
	}
	devices, err := parseTrustedDevices(user.TrustedDevices)
	if err != nil {
		return 0
	}
	now := time.Now().UTC()
	count := 0
	for _, device := range devices {
		if device.ExpiresAt.After(now) {
			count++
		}
	}
	return count
}

func toWebAuthnCredentialOutput(record WebAuthnCredentialRecord) WebAuthnCredentialOutput {
	return WebAuthnCredentialOutput{
		ID:         record.ID,
		Name:       record.Name,
		CreatedAt:  record.CreatedAt,
		LastUsedAt: record.LastUsedAt,
	}
}

func toTrustedDeviceOutput(record TrustedDeviceRecord) TrustedDeviceOutput {
	return TrustedDeviceOutput{
		ID:         record.ID,
		Name:       record.Name,
		CreatedAt:  record.CreatedAt.Format(time.RFC3339),
		LastUsedAt: record.LastUsedAt.Format(time.RFC3339),
		ExpiresAt:  record.ExpiresAt.Format(time.RFC3339),
		LastIP:     record.LastIP,
	}
}
