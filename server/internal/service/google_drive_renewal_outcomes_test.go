package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"backupx/server/internal/apperror"
	"golang.org/x/oauth2"
)

func TestGoogleDriveLifecycleRenewalOutcomes(t *testing.T) {
	s := newOfflineDriveService(t)
	const origin = "https://backup.invalid"
	// Only this context has the simulated token endpoint. All storage writes
	// use the offline provider and the test's own temporary SQLite database.
	responseStatus := http.StatusOK
	responseBody := `{"access_token":"first","refresh_token":"initial","token_type":"Bearer"}`
	exchanges := 0
	client := &http.Client{Transport: driveTokenTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("code") != "temporary-code" {
			t.Fatal("unexpected token exchange request")
		}
		exchanges++
		return &http.Response{
			StatusCode: responseStatus,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(responseBody)),
		}, nil
	})}
	ctx := context.WithValue(t.Context(), oauth2.HTTPClient, client)
	wantError := func(err error, code string) {
		t.Helper()
		var appErr *apperror.AppError
		if !errors.As(err, &appErr) || appErr.Code != code {
			t.Fatalf("want %s, got %v", code, err)
		}
	}
	start := func(request GoogleDriveAuthStartInput) GoogleDriveAuthCompleteInput {
		t.Helper()
		draft, err := s.StartGoogleDriveOAuth(ctx, request, origin)
		if err != nil {
			t.Fatal(err)
		}
		return GoogleDriveAuthCompleteInput{Subject: request.Subject, State: draft.State, Code: "temporary-code"}
	}
	request := newDriveRequest()
	initial, err := s.CompleteGoogleDriveOAuth(ctx, start(request))
	if err != nil || exchanges != 1 {
		t.Fatalf("initial authorization: %v", err)
	}
	previous, err := s.targets.FindByID(ctx, initial.ID)
	if err != nil || previous == nil {
		t.Fatalf("load saved target: %v", err)
	}
	folder := "renewed-folder"
	renew := GoogleDriveAuthStartInput{Subject: request.Subject, TargetID: &initial.ID, FolderID: &folder}
	for _, tc := range []struct {
		status     int
		body, code string
	}{
		{400, `{"error":"invalid_grant"}`, "STORAGE_GOOGLE_OAUTH_EXCHANGE_FAILED"},
		{200, `{"access_token":"temporary","token_type":"Bearer"}`, "STORAGE_GOOGLE_OAUTH_REFRESH_TOKEN_MISSING"},
	} {
		responseStatus, responseBody = tc.status, tc.body
		callback := start(renew)
		_, err = s.CompleteGoogleDriveOAuth(ctx, callback)
		wantError(err, tc.code)
		claimed, err := s.oauthSessions.FindByState(ctx, callback.State)
		if err != nil || claimed == nil || claimed.UsedAt == nil || claimed.PayloadCiphertext != "" {
			t.Fatalf("claimed draft was retained after exchange failure: %v", err)
		}
		current, err := s.targets.FindByID(ctx, initial.ID)
		if err != nil || current == nil || !current.UpdatedAt.Equal(previous.UpdatedAt) || current.ConfigCiphertext != previous.ConfigCiphertext {
			t.Fatalf("failed renewal changed the saved target: %v", err)
		}
	}

	responseStatus = 200
	responseBody = `{"access_token":"second","refresh_token":"renewed","token_type":"Bearer"}`
	retry := start(renew)
	incomplete := retry
	incomplete.Code = ""
	before := exchanges
	_, err = s.CompleteGoogleDriveOAuth(ctx, incomplete)
	wantError(err, "STORAGE_GOOGLE_OAUTH_INVALID")
	updated, err := s.CompleteGoogleDriveOAuth(ctx, retry)
	if err != nil || updated.ID != initial.ID || updated.Config["folderId"] != folder || exchanges != before+1 {
		t.Fatalf("could not retry authorization with a completed form: %v", err)
	}
	current, err := s.targets.FindByID(ctx, updated.ID)
	if err != nil || current == nil {
		t.Fatalf("load renewed target: %v", err)
	}
	stored, err := s.decryptTargetConfig(current)
	if err != nil || stored["refreshToken"] != "renewed" || stored["folderId"] != folder {
		t.Fatalf("renewed storage configuration was not persisted: %v", err)
	}
	_, err = s.CompleteGoogleDriveOAuth(ctx, start(request))
	wantError(err, "STORAGE_TARGET_NAME_EXISTS")
	unchanged, err := s.targets.FindByID(ctx, updated.ID)
	if err != nil || unchanged == nil || unchanged.ConfigCiphertext != current.ConfigCiphertext {
		t.Fatalf("a duplicate name overwrote the existing target: %v", err)
	}
}

func TestGoogleDriveLifecycleDraftAvailability(t *testing.T) {
	s := newOfflineDriveService(t)
	const origin = "https://backup.invalid"
	request := newDriveRequest()
	missing := uint(999)
	request.TargetID = &missing
	_, err := s.StartGoogleDriveOAuth(t.Context(), request, origin)
	var appErr *apperror.AppError
	if !errors.As(err, &appErr) || appErr.Code != "STORAGE_TARGET_NOT_FOUND" {
		t.Fatalf("missing target: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = s.StartGoogleDriveOAuth(ctx, request, origin)
	if !errors.As(err, &appErr) || appErr.Code != "STORAGE_TARGET_GET_FAILED" {
		t.Fatalf("interrupted lookup: %v", err)
	}
	request.TargetID = nil
	_, err = s.StartGoogleDriveOAuth(ctx, request, origin)
	if !errors.As(err, &appErr) || appErr.Code != "STORAGE_GOOGLE_OAUTH_SESSION_FAILED" {
		t.Fatalf("interrupted creation: %v", err)
	}
	draft, err := s.StartGoogleDriveOAuth(t.Context(), request, origin)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CancelGoogleDriveOAuth(t.Context(), request.Subject, draft.State); err != nil {
		t.Fatal(err)
	}
	session, err := s.oauthSessions.FindByState(t.Context(), draft.State)
	if err != nil || session == nil || session.UsedAt == nil || session.PayloadCiphertext != "" {
		t.Fatalf("cancelled draft was not retired: %v", err)
	}
}
