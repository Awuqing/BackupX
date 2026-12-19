package http

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func TestSettingsAuditOmitsCredentialsAndUnrecognizedKeys(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "local-test-pass", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`null`, `{"audit_webhook_url":null}`, `{"audit_webhook_url":"a","audit_webhook_url":""}`, `{}{}`, `{"language":[]}`, `{"site_name":"test"`} {
		doAccountRequest(t, router, session.Token, "PUT", "/settings", body, 400)
	}
	body := `{"site_name":"site","audit_webhook_url":"https://fixture.invalid/","audit_webhook_secret":"fixture","fixture-key":"ignored"}`
	request := func(method, path, input string) string {
		t.Helper()
		rec := doAccountRequest(t, router, session.Token, method, path, input, 200)
		if strings.Contains(rec.Body.String(), "fixture") {
			t.Fatal("unrecognized setting or sensitive input in response")
		}
		return rec.Body.String()
	}
	request("PUT", "/settings", body)
	request("GET", "/settings", "")
	audit := request("GET", "/audit-logs?category=settings", "")
	if !strings.Contains(audit, "site_name") || !strings.Contains(audit, "audit_webhook_secret") {
		t.Fatal("missing audit record")
	}
}

func TestSettingsAuditWebhookAdminOnlyAndWriteOnly(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "local-test-pass", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	const route = "/settings/audit-webhook"
	var key struct{ Data service.ApiKeyCreateResult }
	rec := doAccountRequest(t, router, session.Token, "POST", "/api-keys", `{"name":"op","role":"operator","ttlHours":24}`, 200)
	if err := json.Unmarshal(rec.Body.Bytes(), &key); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "PUT"} {
		doAccountRequest(t, router, key.Data.PlainKey, method, route, "{}", 403)
	}
	request := func(method, body string, status int) string {
		t.Helper()
		rec := doAccountRequest(t, router, session.Token, method, route, body, status)
		if strings.Contains(rec.Body.String(), "fixture") || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("sensitive or cacheable result")
		}
		return rec.Body.String()
	}
	read := func() service.AuditWebhookStatus {
		t.Helper()
		var envelope struct{ Data service.AuditWebhookStatus }
		if err := json.Unmarshal([]byte(request("GET", "", 200)), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Data
	}
	before := read()
	if before.Enabled || before.Revision == "" {
		t.Fatal("initial state")
	}
	for _, body := range []string{`{}`, `{"expectedRevision":"v1","mode":"disabled","secret":null}`, `{"expectedRevision":"v1","mode":"disabled","unknown":"fixture"}`, `{"expectedRevision":"v1","mode":"signed","mode":"disabled"}`} {
		request("PUT", body, 400)
	}
	input := fmt.Sprintf(`{"expectedRevision":%q,"mode":"signed","url":"https://fixture.invalid/path","secret":"fixture-secret"}`, before.Revision)
	request("PUT", input, 200)
	request("PUT", input, 409)
	current := read()
	if !current.Enabled || !current.Signed || !current.Encrypted || current.Revision == before.Revision {
		t.Fatalf("state: %+v", current)
	}
	request("PUT", fmt.Sprintf(`{"expectedRevision":%q,"mode":"disabled"}`, current.Revision), 200)
	if read().Enabled {
		t.Fatal("still enabled")
	}
	rec = doAccountRequest(t, router, session.Token, "GET", "/audit-logs?category=settings", "", 200)
	if strings.Contains(rec.Body.String(), "fixture") || !strings.Contains(rec.Body.String(), "停用审计推送") || !strings.Contains(rec.Body.String(), "启用签名") {
		t.Fatal("unexpected audit detail")
	}
}
