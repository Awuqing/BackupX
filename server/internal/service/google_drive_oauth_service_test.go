package service

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"backupx/server/internal/repository"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
	"golang.org/x/oauth2"
)

type offlineDriveFactory struct {
	storageRclone.GoogleDriveFactory
}

func (offlineDriveFactory) New(context.Context, map[string]any) (storage.StorageProvider, error) {
	return &testStorageProvider{}, nil
}

type driveTokenTransport func(*http.Request) (*http.Response, error)

func (f driveTokenTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func newOfflineDriveService(t *testing.T) *StorageTargetService {
	t.Helper()
	svc, db, _, _, _, _ := newAgentServicePoolTestHarness(t)
	return NewStorageTargetService(svc.storageRepo, repository.NewOAuthSessionRepository(db), storage.NewRegistry(offlineDriveFactory{}), svc.cipher)
}

func driveTokenContext(t *testing.T, check func(*http.Request)) context.Context {
	t.Helper()
	client := &http.Client{Transport: driveTokenTransport(func(req *http.Request) (*http.Response, error) {
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		check(req)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"access_token":"fixture","refresh_token":"private-refresh","token_type":"Bearer","expires_in":3600}`))}, nil
	})}
	return context.WithValue(t.Context(), oauth2.HTTPClient, client)
}

func newDriveRequest() GoogleDriveAuthStartInput {
	return GoogleDriveAuthStartInput{Subject: "user:1", Name: "drive", ClientID: "client-id", ClientSecret: "private-secret"}
}

func TestGoogleDriveOAuthServiceStartAndComplete(t *testing.T) {
	service := newOfflineDriveService(t)
	auth, err := service.StartGoogleDriveOAuth(t.Context(), newDriveRequest(), "https://backup.invalid")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(auth.AuthorizationURL)
	if err != nil || auth.State == "" || u.Query().Get("state") != auth.State || u.Query().Get("redirect_uri") != "https://backup.invalid/storage-targets/google-drive/callback" || strings.Contains(auth.AuthorizationURL, "private-secret") {
		t.Fatal("invalid authorization URL")
	}
	calls := 0
	ctx := driveTokenContext(t, func(req *http.Request) {
		calls++
		if req.Form.Get("code") != "auth-code" || req.Form.Get("client_id") != "client-id" {
			t.Fatal("missing OAuth exchange parameters")
		}
	})
	input := GoogleDriveAuthCompleteInput{State: auth.State, Code: "auth-code"}
	for _, owner := range []string{"", "user:2", "api_key:1:test"} {
		input.Subject = owner
		if _, err := service.CompleteGoogleDriveOAuth(ctx, input); err == nil || calls != 0 {
			t.Fatal("accepted a callback from another identity")
		}
	}
	input.Subject = "user:1"
	result, err := service.CompleteGoogleDriveOAuth(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CompleteGoogleDriveOAuth(ctx, input); err == nil || calls != 1 {
		t.Fatal("reused authorization")
	}
	target, err := service.targets.FindByID(ctx, result.ID)
	if err != nil || target == nil || !codec.IsMaskedString(result.Config["refreshToken"].(string)) || strings.Contains(target.ConfigCiphertext, "private-refresh") {
		t.Fatal("target or masked refresh token missing")
	}
	config, err := service.decryptTargetConfig(target)
	if err != nil || config["refreshToken"] != "private-refresh" {
		t.Fatal("missing stored token")
	}
}
