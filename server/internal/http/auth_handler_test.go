package http

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"backupx/server/internal/security"
	"backupx/server/internal/service"
	"github.com/gin-gonic/gin"
)

// Exercise the router and its session middleware with a fresh SQLite database.
// Keep assertion material, recovery information and session tokens out of test logs.
func authJSON(t *testing.T, router http.Handler, token, method, route string, body any, status int, code string, data any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, "https://backup.test/api/auth"+route, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var response struct {
		Code string          `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("%s %s response: %v", method, route, err)
	}
	if rec.Code != status || response.Code != code {
		t.Fatalf("%s %s: got %d %s, want %d %s", method, route, rec.Code, response.Code, status, code)
	}
	if data != nil {
		if err := json.Unmarshal(response.Data, data); err != nil {
			t.Fatalf("%s %s: %v", method, route, err)
		}
	}
	return rec
}

// The test authenticator implements only the ES256 / none format that BackupX requests.
type testPasskey struct {
	key *ecdsa.PrivateKey
	id  []byte
}

func clientDataForTest(t *testing.T, kind, challenge string) []byte {
	t.Helper()
	raw, err := json.Marshal(security.WebAuthnClientData{Type: kind, Challenge: challenge, Origin: "https://backup.test"})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (p testPasskey) register(t *testing.T, options service.WebAuthnRegistrationOptions) security.WebAuthnRegistrationResponse {
	t.Helper()
	encode := base64.RawURLEncoding.EncodeToString
	rpHash := sha256.Sum256([]byte(options.RP.ID))
	auth := append(rpHash[:], 0x41) // presence and attested credential data
	auth = binary.BigEndian.AppendUint32(auth, 1)
	auth = append(auth, make([]byte, 16)...) // AAGUID
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(p.id)))
	auth = append(auth, p.id...)
	// COSE EC2 map with ES256, P-256, then 32-byte X and Y coordinates.
	auth = append(auth, 0xa5, 1, 2, 3, 0x26, 0x20, 1, 0x21, 0x58, 32)
	auth = append(auth, p.key.X.FillBytes(make([]byte, 32))...)
	auth = append(auth, 0x22, 0x58, 32)
	auth = append(auth, p.key.Y.FillBytes(make([]byte, 32))...)
	if len(auth) > 255 {
		t.Fatal("test attestation exceeds the one-byte CBOR length")
	}
	attestation := []byte("\xa3\x63fmt\x64none\x67attStmt\xa0\x68authData\x58")
	attestation = append(attestation, byte(len(auth)))
	attestation = append(attestation, auth...)
	return security.WebAuthnRegistrationResponse{
		ID: encode(p.id), Type: "public-key",
		Response: security.WebAuthnAttestationResponse{
			ClientDataJSON:    encode(clientDataForTest(t, "webauthn.create", options.Challenge)),
			AttestationObject: encode(attestation),
		},
	}
}

func (p testPasskey) assertLogin(t *testing.T, options service.WebAuthnLoginOptions) *security.WebAuthnLoginAssertion {
	t.Helper()
	encode := base64.RawURLEncoding.EncodeToString
	client := clientDataForTest(t, "webauthn.get", options.Challenge)
	rpHash := sha256.Sum256([]byte(options.RPID))
	auth := binary.BigEndian.AppendUint32(append(rpHash[:], 1), 2)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(append(auth, clientHash[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, p.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return &security.WebAuthnLoginAssertion{
		ID: encode(p.id), Type: "public-key",
		Response: security.WebAuthnAssertionResponse{ClientDataJSON: encode(client), AuthenticatorData: encode(auth), Signature: encode(signature)},
	}
}

func TestAuthPasskeyHTTPRoundTrip(t *testing.T) {
	router, _ := newTestHTTPRouter(t)
	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	var setup service.AuthPayload
	authJSON(t, router, "", "POST", "/setup", service.SetupInput{Username: "operator", DisplayName: "Test", Password: password}, 200, "OK", &setup)
	if setup.Token == "" || setup.User == nil || setup.User.MFAEnabled {
		t.Fatal("unexpected initial account state")
	}
	token := setup.Token

	var opts service.WebAuthnRegistrationOptions
	current := service.WebAuthnRegistrationOptionsInput{CurrentPassword: password}
	authJSON(t, router, token, "POST", "/webauthn/register/options", current, 200, "OK", &opts)
	if opts.RP.ID != "backup.test" || opts.User.Name != "operator" || opts.User.DisplayName != "Test" || opts.Timeout <= 0 || opts.Challenge == "" ||
		len(opts.PubKeyCredParams) != 1 || opts.PubKeyCredParams[0].Alg != -7 || opts.Attestation != "none" || len(opts.ExcludeCredentials) != 0 {
		t.Fatal("unexpected registration options")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	device := testPasskey{key: key, id: make([]byte, 16)}
	if _, err := rand.Read(device.id); err != nil {
		t.Fatal(err)
	}
	credential := device.register(t, opts)
	register := service.WebAuthnRegistrationFinishInput{Credential: credential}
	var profile service.UserOutput
	authJSON(t, router, token, "POST", "/webauthn/register/finish", register, 200, "OK", &profile)
	if !profile.MFAEnabled || !profile.WebAuthnEnabled || profile.WebAuthnCredentialCount != 1 {
		t.Fatal("missing enrolled credential")
	}
	authJSON(t, router, token, "POST", "/webauthn/register/finish", register, 400, "AUTH_WEBAUTHN_CHALLENGE_MISSING", nil)
	authJSON(t, router, token, "POST", "/webauthn/register/options", current, 200, "OK", &opts)
	if len(opts.ExcludeCredentials) != 1 || opts.ExcludeCredentials[0].ID != credential.ID {
		t.Fatal("expected previously enrolled credential excluded")
	}
	register.Credential = device.register(t, opts)
	authJSON(t, router, token, "POST", "/webauthn/register/finish", register, 409, "AUTH_WEBAUTHN_EXISTS", nil)

	login := service.LoginInput{Username: "operator", Password: password}
	var challenge service.LoginChallenge
	authJSON(t, router, "", "POST", "/login", login, 401, "AUTH_2FA_REQUIRED", &challenge)
	if !challenge.Passkey || challenge.Email || challenge.SMS || challenge.TOTP {
		t.Fatal("expected only passkey verification")
	}
	var options service.WebAuthnLoginOptions
	authJSON(t, router, "", "POST", "/webauthn/login/options", login, 200, "OK", &options)
	if options.RPID != opts.RP.ID || options.Challenge == "" || options.Challenge == opts.Challenge ||
		len(options.AllowCredentials) != 1 || options.AllowCredentials[0].ID != credential.ID {
		t.Fatal("unexpected login options")
	}
	login.WebAuthnAssertion = device.assertLogin(t, options)
	login.RememberDevice = true
	login.TrustedDeviceName = "Test browser"
	var session service.AuthPayload
	rec := authJSON(t, router, "", "POST", "/login", login, 200, "OK", &session)
	cookie := findCookie(rec.Result().Cookies(), trustedDeviceCookieName)
	if session.Token == "" || session.User == nil || session.User.ID != setup.User.ID || session.TrustedDeviceToken != "" || cookie == nil || !cookie.Secure || !cookie.HttpOnly {
		t.Fatal("missing login session or secure trusted-device cookie")
	}
	var items []service.WebAuthnCredentialOutput
	authJSON(t, router, session.Token, "GET", "/webauthn/credentials", nil, 200, "OK", &items)
	if len(items) != 1 || items[0].ID == "" || items[0].Name != "通行密钥" || items[0].CreatedAt == "" || items[0].LastUsedAt == "" {
		t.Fatal("credential creation and use were not recorded")
	}
	rec = authJSON(t, router, session.Token, "DELETE", "/webauthn/credentials/"+items[0].ID, current, 200, "OK", &profile)
	cookie = findCookie(rec.Result().Cookies(), trustedDeviceCookieName)
	if profile.MFAEnabled || profile.WebAuthnCredentialCount != 0 || profile.TrustedDeviceCount != 0 || cookie == nil || cookie.MaxAge >= 0 {
		t.Fatal("last credential removal did not clear trusted devices")
	}
	authJSON(t, router, session.Token, "GET", "/webauthn/credentials", nil, 200, "OK", &items)
	if len(items) != 0 {
		t.Fatal("deleted credential still listed")
	}
}

func TestAuthHandlersRequireSessionSubject(t *testing.T) {
	handler := NewAuthHandler(nil)
	for name, handle := range map[string]gin.HandlerFunc{
		"profile": handler.Profile, "password": handler.ChangePassword,
		"prepare": handler.PrepareTwoFactor, "enable": handler.EnableTwoFactor,
		"disable": handler.DisableTwoFactor, "recovery": handler.RegenerateRecoveryCodes,
		"configure": handler.ConfigureOTP, "register": handler.BeginWebAuthnRegistration,
		"finish": handler.FinishWebAuthnRegistration, "list": handler.ListWebAuthnCredentials,
		"delete": handler.DeleteWebAuthnCredential, "devices": handler.ListTrustedDevices,
		"revoke": handler.RevokeTrustedDevice,
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest("GET", "/", nil)
			handle(c)
			if rec.Code != http.StatusUnauthorized || !bytes.Contains(rec.Body.Bytes(), []byte("AUTH_INVALID_SUBJECT")) {
				t.Errorf("missing subject: %d", rec.Code)
			}
		})
	}
}

func TestAuthRequestContextUsesBrowserOrigin(t *testing.T) {
	for _, tc := range []struct{ url, host, proto, origin, rp, want string }{
		{"https://example.test:8443", "", "", "", "example.test", "https://example.test:8443"},
		{"http://internal:8080", "edge.test:443, internal", "https, http", "", "edge.test", "https://edge.test:443"},
		{"https://edge.test", "", "", "https://edge.test:444", "edge.test", "https://edge.test:444"},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", tc.url, nil)
		c.Request.Header.Set("X-Forwarded-Host", tc.host)
		c.Request.Header.Set("X-Forwarded-Proto", tc.proto)
		c.Request.Header.Set("Origin", tc.origin)
		if got := webAuthnRequestContext(c); got.RPID != tc.rp || got.Origin != tc.want || !requestIsSecure(c) {
			t.Errorf("unexpected request metadata: %+v", got)
		}
	}
}
