package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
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
		verifier := req.Form.Get("code_verifier")
		if verifier == "" || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("code_challenge") != oauth2.S256ChallengeFromVerifier(verifier) || strings.Contains(auth.AuthorizationURL, verifier) {
			t.Fatal("PKCE challenge not bound to the exchange")
		}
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
	if auth.FlowID == "" || result.OAuthFlowID != auth.FlowID || strings.Contains(auth.AuthorizationURL, auth.FlowID) {
		t.Fatal("invalid flow correlation")
	}
	saved, err := service.Get(ctx, result.ID)
	if err != nil || saved.OAuthFlowID != "" {
		t.Fatal("authorization ID persisted in target")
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

func TestGoogleDriveRenewalKeepsQuotaAndRejectsStaleUpdates(t *testing.T) {
	s := newOfflineDriveService(t)
	const origin = "https://backup.invalid"
	request := newDriveRequest()
	name, folder, quota, enabled := "weekly", "folder", int64(1024), false
	request.Description, request.FolderID, request.QuotaBytes, request.Enabled = &name, &folder, &quota, &enabled
	start := func() GoogleDriveAuthCompleteInput {
		t.Helper()
		auth, err := s.StartGoogleDriveOAuth(t.Context(), request, origin)
		if err != nil {
			t.Fatal(err)
		}
		return GoogleDriveAuthCompleteInput{State: auth.State, Subject: request.Subject, Code: "fixture"}
	}
	ctx := driveTokenContext(t, func(*http.Request) {})
	save := func(input GoogleDriveAuthCompleteInput) *StorageTargetDetail {
		t.Helper()
		result, err := s.CompleteGoogleDriveOAuth(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	check := func(result *StorageTargetDetail) {
		t.Helper()
		if result.QuotaBytes != quota || result.Enabled != enabled || result.Description != name || result.Config["folderId"] != folder {
			t.Fatal("unexpected Drive storage settings")
		}
	}
	initial := save(start())
	check(initial)
	request = GoogleDriveAuthStartInput{TargetID: &initial.ID, Subject: request.Subject}
	renewed := save(start())
	check(renewed)
	old := start()
	request.ExpectedUpdatedAt = &renewed.UpdatedAt
	name, folder, quota, enabled = "", "", 0, true
	request.Description, request.FolderID, request.QuotaBytes, request.Enabled = &name, &folder, &quota, &enabled
	check(save(start()))
	beforeExchange := driveTokenContext(t, func(*http.Request) { t.Fatal("exchanged a stale authorization") })
	var appErr *apperror.AppError
	if _, err := s.CompleteGoogleDriveOAuth(beforeExchange, old); !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatal("allowed stale callback")
	}
	if _, err := s.StartGoogleDriveOAuth(ctx, request, origin); !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatal("accepted stale start")
	}
	request.ExpectedUpdatedAt = nil
	pending := start()
	conflict := driveTokenContext(t, func(*http.Request) {
		item, err := s.targets.FindByID(ctx, initial.ID)
		if err != nil {
			t.Fatal(err)
		}
		item.Name = "changed"
		if err := s.targets.Update(ctx, item); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := s.CompleteGoogleDriveOAuth(conflict, pending); !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatal("overwrote a concurrent edit")
	}
	current, err := s.Get(ctx, initial.ID)
	if err != nil || current.Name != "changed" {
		t.Fatal("lost concurrent changes")
	}
}

func TestGoogleDriveAuthorizationOriginAndExpiredDrafts(t *testing.T) {
	s := newOfflineDriveService(t)
	ctx := t.Context()
	for _, origin := range []string{"null", "ftp://example.org", "https://user@host/", "https://host/path", "https://host/?", "https://host#id", "https://:443", "//example.org"} {
		if _, err := s.StartGoogleDriveOAuth(ctx, newDriveRequest(), origin); err == nil {
			t.Fatalf("accepted origin %s", origin)
		}
	}
	if normalizeOrigin(" http://[::1]:8340/ ") != "http://[::1]:8340" {
		t.Fatal("IPv6 origin rejected")
	}
	stale := &model.OAuthSession{ProviderType: storage.TypeGoogleDrive, State: "old", PayloadCiphertext: "expired", ExpiresAt: time.Now().Add(-time.Second)}
	if err := s.oauthSessions.Create(ctx, stale); err != nil {
		t.Fatal(err)
	}
	a, err := s.StartGoogleDriveOAuth(ctx, newDriveRequest(), "https://backup.invalid")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.StartGoogleDriveOAuth(ctx, newDriveRequest(), "https://backup.invalid")
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.oauthSessions.FindByState(ctx, stale.State)
	if err != nil || before != nil {
		t.Fatal("expired draft retained")
	}
	active, err := s.oauthSessions.FindByState(ctx, a.State)
	if err != nil || active == nil || a.State == b.State {
		t.Fatal("active authorization invalidated")
	}
}
