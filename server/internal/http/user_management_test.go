package http

import (
	"encoding/json"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/security"
	"backupx/server/internal/service"
)

func TestUserHTTPRecipientUpdatesAndAccountRemoval(t *testing.T) {
	ctx := t.Context()
	router, auth, db := newTestHTTPRouterWithDB(t)
	adminPassword, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := auth.Setup(ctx, service.SetupInput{Username: "admin", DisplayName: "Admin", Password: adminPassword})
	if err != nil {
		t.Fatal(err)
	}
	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path string, body any, status int, code string) service.UserSummary {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rec := doAccountRequest(t, router, admin.Token, method, "/users"+path, string(raw), status)
		if strings.Contains(rec.Body.String(), password) || strings.Contains(rec.Body.String(), "passwordHash") {
			t.Fatal("account credential in user response")
		}
		var reply struct {
			Code string
			Data service.UserSummary
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || reply.Code != code {
			t.Fatalf("%s %s: got %s, want %s: %v", method, path, reply.Code, code, err)
		}
		return reply.Data
	}

	account := service.UserUpsertInput{
		Username: "operator", DisplayName: "Ops", Role: "operator", Password: password,
		Email: "staff@example.org", Phone: "5550100",
	}
	created := request("POST", "", account, 200, "OK")
	if created.ID != 2 || created.Email != account.Email || created.Phone != account.Phone {
		t.Fatal("missing account contacts")
	}
	request("POST", "", account, 409, "USER_USERNAME_EXISTS")
	account.Password = ""
	account.Username = "admin"
	request("PUT", "/2", account, 409, "USER_USERNAME_EXISTS")
	account.Username = "operator"

	// Model an already enrolled account with one pending login. No delivery is needed.
	if err := db.Model(&model.User{}).Where("id = ?", created.ID).Updates(map[string]any{
		"email_otp_enabled": true, "sms_otp_enabled": true, "out_of_band_otp_ciphertext": "pending",
	}).Error; err != nil {
		t.Fatal(err)
	}
	users := repository.NewUserRepository(db)
	load := func() *model.User {
		t.Helper()
		user, err := users.FindByID(ctx, created.ID)
		if err != nil || user == nil {
			t.Fatalf("read account: %v", err)
		}
		return user
	}
	account.Email = "first@example.org,second@example.org"
	request("PUT", "/2", account, 400, "AUTH_EMAIL_INVALID")
	account.Email = "new@example.org"
	account.Phone = "5550101,5550102"
	request("PUT", "/2", account, 400, "AUTH_PHONE_INVALID")
	if user := load(); user.Email != created.Email || user.Phone != created.Phone || user.OutOfBandOTPCiphertext != "pending" {
		t.Fatal("rejected changes affected active contacts or pending login")
	}
	account.Phone = "5550101"
	current := request("PUT", "/2", account, 200, "OK")
	if current.Email != account.Email || current.Phone != account.Phone || !current.EmailOTPEnabled || !current.SMSOTPEnabled || load().OutOfBandOTPCiphertext != "" {
		t.Fatal("recipient update should retain the channels but clear pending login")
	}
	account.Email = ""
	current = request("PUT", "/2", account, 200, "OK")
	if current.EmailOTPEnabled || !current.SMSOTPEnabled || !current.MFAEnabled {
		t.Fatal("removing email should leave SMS enabled")
	}
	account.Phone = ""
	current = request("PUT", "/2", account, 200, "OK")
	if current.MFAEnabled || current.SMSOTPEnabled {
		t.Fatal("removing the last contact should deactivate its factor")
	}

	version := load().SessionVersion
	request("POST", "/2/revoke-sessions", nil, 200, "OK")
	request("POST", "/2/2fa/reset", nil, 200, "OK")
	if load().SessionVersion != version+2 {
		t.Fatal("both session revocation and MFA reset should invalidate earlier sessions")
	}
	request("DELETE", "/2", nil, 200, "OK")
	if user, err := users.FindByID(ctx, created.ID); user != nil || err != nil {
		t.Fatalf("account was not removed: %v", err)
	}
	for _, action := range []struct{ method, suffix string }{
		{"PUT", ""}, {"DELETE", ""}, {"POST", "/revoke-sessions"}, {"POST", "/2fa/reset"},
	} {
		request(action.method, "/2"+action.suffix, account, 404, "USER_NOT_FOUND")
		request(action.method, "/bad"+action.suffix, account, 400, "INVALID_ID")
	}
	request("POST", "", false, 400, "USER_INVALID")
	request("PUT", "/1", false, 400, "USER_INVALID")
}
