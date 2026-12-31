package security

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAuthWebAuthnChallengeEncoding(t *testing.T) {
	challenge, err := GenerateWebAuthnChallenge()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil || len(raw) != WebAuthnChallengeBytes {
		t.Fatalf("challenge length=%d, err=%v", len(raw), err)
	}
	for _, encoded := range []string{challenge, base64.URLEncoding.EncodeToString(raw)} {
		got, err := DecodeBase64URL(" " + encoded + " ")
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("challenge round trip failed: %v", err)
		}
	}
	if _, err := DecodeBase64URL(" "); err == nil {
		t.Fatal("blank challenge accepted")
	}
}

func TestAuthWebAuthnClientAndAuthenticatorData(t *testing.T) {
	const rp = "backup.test"
	const origin = "https://backup.test"
	challenge, err := GenerateWebAuthnChallenge()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(WebAuthnClientData{Type: "webauthn.get", Challenge: challenge, Origin: origin})
	if err != nil {
		t.Fatal(err)
	}
	if err := validateWebAuthnClientData(data, "webauthn.get", challenge, origin); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ kind, challenge, origin, reason string }{
		{"webauthn.create", challenge, origin, "type"},
		{"webauthn.get", "expired", origin, "challenge"},
		{"webauthn.get", challenge, "https://other.test", "origin"},
	} {
		if err := validateWebAuthnClientData(data, tc.kind, tc.challenge, tc.origin); err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("expected %s validation error, got %v", tc.reason, err)
		}
	}
	rpHash := sha256.Sum256([]byte(rp))
	header := append(rpHash[:], 1)
	header = binary.BigEndian.AppendUint32(header, 42)
	if count, err := parseAssertionAuthenticatorData(header, rp, 41); err != nil || count != 42 {
		t.Fatalf("assertion count=%d, err=%v", count, err)
	}
	if _, err := parseAssertionAuthenticatorData(header, rp, 42); err == nil {
		t.Fatal("expected an increasing counter")
	}
	if _, err := parseAssertionAuthenticatorData(header, "other.test", 0); err == nil {
		t.Fatal("expected RP ID mismatch")
	}
	if _, err := parseAttestedCredentialData(header, rp); err == nil {
		t.Fatal("assertion used as registration")
	}
	header[32] = 0
	if _, err := parseAssertionAuthenticatorData(header, rp, 0); err == nil {
		t.Fatal("expected user presence")
	}
	if _, err := parseAssertionAuthenticatorData(header[:32], rp, 0); err == nil {
		t.Fatal("expected incomplete header")
	}
}

func TestAuthWebAuthnCBORValues(t *testing.T) {
	// Include extended integer widths and the small scalar types used in authenticator metadata.
	encoded := []byte{0x88, 0x18, 24, 0x19, 1, 0, 0x1a, 0, 1, 0, 0, 0x1b, 0, 0, 0, 1, 0, 0, 0, 0, 0xf4, 0xf5, 0xf6, 0xa1, 0x61, 'x', 0x41, 7}
	want := []any{int64(24), int64(256), int64(65536), int64(1 << 32), false, true, nil, map[any]any{"x": []byte{7}}}
	got, err := parseCBORExact(encoded)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded %v, err=%v", got, err)
	}
	if _, err := parseCBORExact(append(encoded, 0)); err == nil {
		t.Fatal("expected exactly one CBOR object")
	}
	for _, prefix := range [][]byte{{0x18}, {0x19, 1}, {0x1a, 1}, {0x1b, 1}, {0x42, 1}, {0x62, 1}, {0x81}, {0xa1}, {0xa1, 1}} {
		if _, err := parseCBORExact(prefix); err == nil {
			t.Errorf("expected incomplete value for %x", prefix)
		}
	}
}

func TestAuthNumericCodeFormat(t *testing.T) {
	code, err := GenerateNumericOTP()
	if err != nil || len(code) != LoginOTPDigits || strings.Trim(code, "0123456789") != "" {
		t.Fatalf("invalid numeric code format: %v", err)
	}
	if NormalizeNumericOTP(" "+code+" ") != code {
		t.Fatal("code whitespace was not removed")
	}
	if NormalizeTOTPCode(" 012 345 ") != "012345" {
		t.Fatal("leading zero or whitespace normalization failed")
	}
}
