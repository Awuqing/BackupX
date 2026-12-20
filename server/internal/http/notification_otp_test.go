package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/service"
)

func TestLoginOTPAssignmentRequiresAdminAndConfirmedTarget(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "local-test-pass", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, status int) string {
		t.Helper()
		reply := doAccountRequest(t, router, session.Token, method, path, body, status)
		if strings.Contains(reply.Body.String(), "private-fixture") {
			t.Fatal("endpoint in response or audit")
		}
		return reply.Body.String()
	}
	route := "/notifications/1/login-otp"
	endpoint := "https://sms.invalid/private-fixture"
	create := `{"name":"gateway","type":"webhook","config":{"url":"` + endpoint + `"},"enabled":true,"loginOtp":true}`
	read := func(data string) service.NotificationDetail {
		t.Helper()
		var resp struct{ Data service.NotificationDetail }
		if err := json.Unmarshal([]byte(data), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Data
	}
	target := read(request("POST", "/notifications", create, 200))
	if target.ID != 1 || target.LoginOTP || target.UpdatedAt.IsZero() {
		t.Fatal("ordinary create assigned a login channel")
	}
	otp := `{"currentPassword":"local-test-pass","channel":"sms","enabled":true,"phone":"5550100"}`
	request("PUT", "/auth/otp/config", otp, 409)
	request("PUT", "/auth/otp/config", `{"currentPassword":"local-test-pass","channel":"sms"}`, 400)
	assignment := func(enabled bool, previous uint, updated time.Time, url string) string {
		return fmt.Sprintf(`{"enabled":%t,"previousId":%d,"expectedUpdatedAt":%q,"endpoint":%q}`, enabled, previous, updated.Format(time.RFC3339Nano), url)
	}
	set := assignment(true, 0, target.UpdatedAt, endpoint)
	var op struct{ Data service.ApiKeyCreateResult }
	if err := json.Unmarshal([]byte(request("POST", "/api-keys", `{"name":"op","role":"operator","ttlHours":24}`, 200)), &op); err != nil {
		t.Fatal(err)
	}
	doAccountRequest(t, router, op.Data.PlainKey, "PUT", route, set, 403)
	request("PUT", route, "{}", 400)
	request("PUT", route, assignment(true, 0, target.UpdatedAt, "https://wrong.invalid/"), 400)
	request("PUT", route, set, 200)
	request("PUT", route, set, 409)
	request("PUT", "/auth/otp/config", otp, 200)
	wrong := request("POST", "/auth/login", `{"username":"admin","password":"incorrect-example"}`, 401)
	if strings.Contains(wrong, "sms") || strings.Contains(wrong, "deliveryUnavailable") {
		t.Fatal("methods returned before password verification")
	}
	required := request("POST", "/auth/login", `{"username":"admin","password":"local-test-pass"}`, 401)
	var challenge struct {
		Code string
		Data map[string]bool
	}
	if err := json.Unmarshal([]byte(required), &challenge); err != nil || challenge.Code != "AUTH_2FA_REQUIRED" || len(challenge.Data) != 5 || !challenge.Data["sms"] || challenge.Data["email"] || challenge.Data["totp"] || challenge.Data["passkey"] || challenge.Data["deliveryUnavailable"] {
		t.Fatalf("incorrect login methods: %v", err)
	}
	target = read(request("GET", "/notifications/1", "", 200))
	if !target.LoginOTP {
		t.Fatal("login designation missing from detail")
	}
	unset := assignment(false, 1, target.UpdatedAt, "")
	request("PUT", route, unset, 409)
	request("PUT", "/notifications/1", create, 409)
	request("DELETE", "/notifications/1", "", 409)
	request("PUT", "/auth/otp/config", strings.Replace(otp, "true", "false", 1), 200)
	request("PUT", route, unset, 200)
	log := request("GET", "/audit-logs?category=notification", "", 200)
	if !strings.Contains(log, "otp_assign") || !strings.Contains(log, "otp_unassign") {
		t.Fatal("missing binding audit")
	}
}
