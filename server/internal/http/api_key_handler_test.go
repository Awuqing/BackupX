package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func doAccountRequest(t *testing.T, router http.Handler, token, method, route, body string, status int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api"+route, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("%s %s: got %d, want %d", method, route, rec.Code, status)
	}
	return rec
}

func TestAPIKeyToggleNeedsExplicitState(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	rec := doAccountRequest(t, router, session.Token, "POST", "/api-keys", `{"name":"integration","role":"viewer","ttlHours":24}`, 200)
	var result struct {
		Data service.ApiKeyCreateResult `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	key := result.Data.PlainKey
	if key == "" {
		t.Fatal("expected a key on creation")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("API key response must not be cached")
	}
	doAccountRequest(t, router, key, "GET", "/api-keys", "", 403)
	doAccountRequest(t, router, key, "GET", "/backup/tasks", "", 200)
	route := "/api-keys/1/toggle"
	doAccountRequest(t, router, session.Token, "PUT", route, `{"disabled":true}`, 200)
	for _, invalid := range []string{`{}`, `{"disabled":null}`, `{"enabled":true}`, `{"disabled":0}`} {
		doAccountRequest(t, router, session.Token, "PUT", route, invalid, 400)
	}
	doAccountRequest(t, router, key, "GET", "/backup/tasks", "", 401)
	doAccountRequest(t, router, session.Token, "PUT", route, `{"disabled":false}`, 200)
	doAccountRequest(t, router, key, "GET", "/backup/tasks", "", 200)
	list := doAccountRequest(t, router, session.Token, "GET", "/api-keys", "", 200)
	if strings.Contains(list.Body.String(), key) {
		t.Fatal("list exposed credential")
	}
	doAccountRequest(t, router, session.Token, "DELETE", "/api-keys/1", "", 200)
	doAccountRequest(t, router, key, "GET", "/backup/tasks", "", 401)
}
