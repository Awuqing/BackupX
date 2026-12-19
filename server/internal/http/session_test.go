package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"backupx/server/internal/service"
)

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
