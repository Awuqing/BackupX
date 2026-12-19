package http

import (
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
