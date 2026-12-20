package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"backupx/server/internal/service"
)

func TestProtectCurrentAdminEvenWithOtherAdmins(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	doAccountRequest(t, router, admin.Token, "POST", "/users", `{"username":"another","password":"local-test-only","role":"admin","displayName":"Other"}`, 200)
	for _, body := range []string{`{"username":"admin","displayName":"Admin","role":"admin","disabled":true}`, `{"username":"admin","displayName":"Admin","role":"operator"}`} {
		doAccountRequest(t, router, admin.Token, "PUT", "/users/1", body, 400)
	}
	doAccountRequest(t, router, admin.Token, "DELETE", "/users/1", "", 400)
	doAccountRequest(t, router, admin.Token, "GET", "/users", "", 200)
}

func TestSelfManagementClearsTrustedCookie(t *testing.T) {
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/users/1/revoke-sessions", ""},
		{"POST", "/users/1/2fa/reset", ""},
		{"PUT", "/users/1", `{"username":"admin","password":"changed-password","displayName":"Admin","role":"admin"}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			router, auth := newTestHTTPRouter(t)
			admin, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
			if err != nil {
				t.Fatal(err)
			}
			rec := doAccountRequest(t, router, admin.Token, tc.method, tc.path, tc.body, 200)
			cookie := findCookie(rec.Result().Cookies(), trustedDeviceCookieName)
			if cookie == nil || cookie.MaxAge >= 0 || cookie.Value != "" {
				t.Fatal("expected trusted cookie removal")
			}
			doAccountRequest(t, router, admin.Token, "GET", "/auth/profile", "", 401)
		})
	}
}

func TestAdminEndsSessionsAndChangesRoles(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	ctx := t.Context()
	admin, err := auth.Setup(ctx, service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	login := func() string {
		t.Helper()
		current, err := auth.Login(ctx, service.LoginInput{Username: "staff", Password: "local-test-only"}, "local")
		if err != nil {
			t.Fatal(err)
		}
		return current.Token
	}
	doAccountRequest(t, router, admin.Token, "POST", "/users", `{"username":"staff","password":"local-test-only","role":"operator","displayName":"Staff"}`, 200)
	first := login()
	const route = "/users/2/revoke-sessions"
	doAccountRequest(t, router, first, "POST", route, "", 403)
	doAccountRequest(t, router, admin.Token, "POST", route, "", 200)
	doAccountRequest(t, router, first, "GET", "/backup/tasks", "", 401)
	second := login()
	doAccountRequest(t, router, admin.Token, "PUT", "/users/2", `{"username":"staff","displayName":"Staff","role":"viewer"}`, 200)
	doAccountRequest(t, router, second, "GET", "/backup/tasks", "", 401)
	viewer := login()
	doAccountRequest(t, router, viewer, "GET", "/storage-targets/google-drive/callback?error=cancelled", "", 403)
	doAccountRequest(t, router, viewer, "POST", "/storage-targets/google-drive/complete", "{}", 403)
	doAccountRequest(t, router, viewer, "GET", "/storage-targets/1/delete-preview", "", 403)
	doAccountRequest(t, router, viewer, "POST", "/storage-targets/google-drive/cancel", "{}", 403)
	doAccountRequest(t, router, viewer, "POST", "/storage-targets/1/test-draft", "{}", 403)
	doAccountRequest(t, router, viewer, "GET", "/backup/tasks", "", 200)
	doAccountRequest(t, router, viewer, "POST", route, "", 403)
	doAccountRequest(t, router, admin.Token, "PUT", "/users/2", `{"username":"staff","displayName":"Staff","role":"viewer","disabled":true}`, 200)
	doAccountRequest(t, router, viewer, "GET", "/backup/tasks", "", 401)
	doAccountRequest(t, router, admin.Token, "PUT", "/users/2", `{"username":"staff","displayName":"Staff","role":"viewer"}`, 200)
	doAccountRequest(t, router, viewer, "GET", "/backup/tasks", "", 401)
	doAccountRequest(t, router, admin.Token, "GET", "/api-keys", "", 200)
}

func TestSessionAfterPasswordChange(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	ctx := t.Context()
	session, err := auth.Setup(ctx, service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	check := func(token string, want int) {
		t.Helper()
		for _, route := range []string{"/api/auth/profile", "/api/backup/tasks", "/api/storage-targets"} {
			req := httptest.NewRequest(http.MethodGet, route, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Fatalf("%s: status %d, want %d", route, rec.Code, want)
			}
		}
	}
	check(session.Token, http.StatusOK)
	if err := auth.ChangePassword(ctx, "1", service.ChangePasswordInput{OldPassword: "password-123", NewPassword: "next-password"}); err != nil {
		t.Fatal(err)
	}
	check(session.Token, http.StatusUnauthorized)
	current, err := auth.Login(ctx, service.LoginInput{Username: "admin", Password: "next-password"}, "local")
	if err != nil {
		t.Fatal(err)
	}
	check(current.Token, http.StatusOK)
	check(session.Token, http.StatusUnauthorized)
}
