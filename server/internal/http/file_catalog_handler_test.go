package http

import (
	"encoding/json"
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func TestFileCatalogIsAuthenticatedAndReadOnly(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	ctx := t.Context()
	admin, err := auth.Setup(ctx, service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	doAccountRequest(t, router, admin.Token, "POST", "/users", `{"username":"reader","password":"local-test-only","role":"viewer","displayName":"Reader"}`, 200)
	reader, err := auth.Login(ctx, service.LoginInput{Username: "reader", Password: "local-test-only"}, "local")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, route, body string
		status              int
	}{
		{"GET", "/file-points?taskId=1", "", 200},
		{"GET", "/file-points?taskId=0", "", 400},
		{"GET", "/file-points?taskId=1&beforeId=-1", "", 400},
		{"GET", "/file-points?taskId=1&limit=101", "", 400},
		{"POST", "/1/files", `{"taskId":1,"directory":"site"}`, 404},
		{"POST", "/1/files", `{"taskId":1,"pageSize":201}`, 400},
		{"POST", "/1/files", `{"taskId":1,"directory":"../bad"}`, 400},
		{"POST", "/1/files", `{"taskId":1,"keyword":"` + strings.Repeat("a", 65536) + `"}`, 400},
		{"POST", "/file-history", `{"taskId":1,"keyword":"index"}`, 200},
		{"POST", "/file-history", `{"taskId":1,"path":"a"}`, 400},
		{"POST", "/1/restore", `{"selectedPaths":["site"]}`, 403},
	} {
		path := "/backup/records" + tc.route
		doAccountRequest(t, router, "", tc.method, path, tc.body, 401)
		rec := doAccountRequest(t, router, reader.Token, tc.method, path, tc.body, tc.status)
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: missing no-store", path)
		}
		if tc.status == 200 {
			var result struct{ Data struct{ Items []any } }
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Data.Items == nil || len(result.Data.Items) != 0 {
				t.Errorf("unexpected empty response: %v %s", err, rec.Body.String())
			}
		}
	}
}
