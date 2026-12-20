package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
)

func TestStorageDetailsRedactDynamicAndLegacyOptions(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	s := NewStorageTargetService(svc.storageRepo, nil, storageRclone.NewDefaultRegistry(), svc.cipher)
	for _, tc := range []struct {
		kind string
		key  string
	}{
		{"sftp", "key_pem"}, {"rclone", "custom_credential"}, {"unknown_backend", "private_option"}, {"webdav", "Password"}, {"s3", "SecretAccessKey"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			item, err := svc.storageRepo.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			item.Type = tc.kind
			item.ConfigCiphertext, err = svc.cipher.EncryptJSON(map[string]any{tc.key: "private fixture"})
			if err != nil {
				t.Fatal(err)
			}
			if err := svc.storageRepo.Update(ctx, item); err != nil {
				t.Fatal(err)
			}
			detail, err := s.Get(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			if value, ok := detail.Config[tc.key].(string); !ok || !codec.IsMaskedString(value) {
				t.Fatal("private option returned in storage details")
			}
		})
	}
}

func TestStorageCredentialsBoundToConnection(t *testing.T) {
	s := &StorageTargetService{registry: storageRclone.NewDefaultRegistry()}
	const mask = "********"
	for _, tc := range []struct {
		kind   string
		stored map[string]any
		change map[string]any
	}{
		{"webdav", map[string]any{"endpoint": "old", "username": "u", "password": "p"}, map[string]any{"Endpoint": "new", "username": "u", "password": mask}},
		{"webdav", map[string]any{"username": "u", "password": "p"}, map[string]any{"username": "new", "password": ""}},
		{"ftp", map[string]any{"host": "old", "password": "p"}, map[string]any{"host": "new"}},
		{"ftp", map[string]any{"useTLS": true, "password": "p"}, map[string]any{"useTLS": false}},
		{"ftp", map[string]any{"port": 21, "password": "p"}, map[string]any{"port": 22}},
		{"s3", map[string]any{"bucket": "old", "secretAccessKey": "p"}, map[string]any{"bucket": "new"}},
		{"s3", map[string]any{"endpoint": "old", "minioMetricsToken": "p"}, map[string]any{"endpoint": "new", "minioMetricsToken": mask}},
		{"aliyun_oss", map[string]any{"region": "old", "secretAccessKey": "p"}, map[string]any{"region": "new"}},
		{"google_drive", map[string]any{"clientId": "old", "refreshToken": "p"}, map[string]any{"clientId": "new"}},
		{"sftp", map[string]any{"host": "old", "key_pem": "p"}, map[string]any{"host": "new"}},
		{"rclone", map[string]any{"backend": "old", "custom_token": "p"}, map[string]any{"backend": "new"}},
	} {
		var problem *apperror.AppError
		if _, err := s.mergeStorageCredentials(tc.kind, tc.stored, tc.change, ""); !errors.As(err, &problem) || problem.Code != "STORAGE_CREDENTIAL_REQUIRED" {
			t.Fatalf("%s reused stored credentials: %v", tc.kind, err)
		}
	}
	base := map[string]any{"endpoint": "old", "username": "alice", "password": "saved"}
	next, err := s.mergeStorageCredentials("webdav", base, map[string]any{"basePath": "folder", "password": mask}, "")
	if err != nil || next["password"] != "saved" {
		t.Fatalf("same connection: %v", err)
	}
	next, err = s.mergeStorageCredentials("webdav", base, map[string]any{"endpoint": "new", "username": "bob", "password": "new password"}, "")
	if err != nil || next["password"] != "new password" || base["password"] != "saved" {
		t.Fatalf("replacement: %v", err)
	}
	next, err = s.mergeStorageCredentials("s3", map[string]any{"endpoint": "old", "minioMetricsToken": "saved"}, map[string]any{"endpoint": "new", "minioMetricsToken": nil}, "")
	if _, present := next["minioMetricsToken"]; present || err != nil {
		t.Fatalf("clear optional: %v", err)
	}
	if _, err := s.mergeStorageCredentials("ftp", nil, map[string]any{"password": mask}, ""); err == nil {
		t.Fatal("accepted a placeholder as a new password")
	}
	if _, err := s.mergeStorageCredentials("webdav", base, map[string]any{"endpoint": "a", "Endpoint": "b"}, ""); err == nil {
		t.Fatal("accepted ambiguous endpoint")
	}
}

func TestStorageCredentialsCheckedBeforeDraftTestAndSave(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	s := NewStorageTargetService(svc.storageRepo, nil, storageRclone.NewDefaultRegistry(), svc.cipher)
	item, err := s.targets.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	item.Type = "webdav"
	item.ConfigCiphertext, err = svc.cipher.EncryptJSON(map[string]any{"endpoint": "old", "username": "fixture", "password": "private fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.targets.Update(ctx, item); err != nil {
		t.Fatal(err)
	}
	draft := StorageTargetUpsertInput{Name: "changed", Type: item.Type, Config: map[string]any{"endpoint": "new"}}
	err = s.TestConnection(ctx, StorageTargetTestInput{TargetID: &item.ID, Payload: draft})
	_, updateErr := s.Update(ctx, item.ID, draft)
	for _, issue := range []error{err, updateErr} {
		var problem *apperror.AppError
		if !errors.As(issue, &problem) || problem.Code != "STORAGE_CREDENTIAL_REQUIRED" || strings.Contains(issue.Error(), "fixture") {
			t.Fatalf("unexpected storage error %v", issue)
		}
	}
	after, err := s.targets.FindByID(ctx, item.ID)
	if err != nil || after.ConfigCiphertext != item.ConfigCiphertext || after.Name != item.Name || after.LastTestedAt != nil {
		t.Fatalf("rejected changes were applied: %v", err)
	}
}

func TestGoogleDriveDraftRequiresMatchingClientSecret(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	s := NewStorageTargetService(svc.storageRepo, nil, storageRclone.NewDefaultRegistry(), svc.cipher)
	target, err := s.targets.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	target.Type = "google_drive"
	target.ConfigCiphertext, err = svc.cipher.EncryptJSON(map[string]any{"clientId": "client", "clientSecret": "saved"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.targets.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
	request := GoogleDriveAuthStartInput{TargetID: &target.ID, ClientID: "********", ClientSecret: "********"}
	draft, err := s.buildGoogleDriveDraft(ctx, request, "https://backup.invalid")
	if err != nil || draft.ClientSecret != "saved" {
		t.Fatalf("existing client: %v", err)
	}
	request.ClientID = "other"
	if draft, err := s.buildGoogleDriveDraft(ctx, request, "https://backup.invalid"); err == nil || draft != nil {
		t.Fatal("old secret accepted for another client")
	}
	request.ClientSecret = "replacement"
	draft, err = s.buildGoogleDriveDraft(ctx, request, "https://backup.invalid")
	if err != nil || draft.ClientSecret != "replacement" {
		t.Fatalf("updated client: %v", err)
	}
}

func TestStorageRevisionCheckedBeforeMergingOrTesting(t *testing.T) {
	ctx := t.Context()
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	s := NewStorageTargetService(svc.storageRepo, nil, storageRclone.NewDefaultRegistry(), svc.cipher)
	before, err := s.Get(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	p := StorageTargetUpsertInput{Name: "current", Type: before.Type, Enabled: true, Config: before.Config, ExpectedUpdatedAt: &before.UpdatedAt}
	if _, err := s.Update(ctx, before.ID, p); err != nil {
		t.Fatal(err)
	}
	p.Name = "stale"
	p.Config = map[string]any{"basePath": 123}
	_, updateErr := s.Update(ctx, before.ID, p)
	testErr := s.TestConnection(ctx, StorageTargetTestInput{TargetID: &before.ID, Payload: p})
	for _, err := range []error{updateErr, testErr} {
		var problem *apperror.AppError
		if !errors.As(err, &problem) || problem.Status != 409 || problem.Code != "STORAGE_TARGET_CHANGED" {
			t.Fatalf("stale revision accepted or reached provider: %v", err)
		}
	}
	after, err := s.Get(ctx, 1)
	if err != nil || after.Name != "current" || after.LastTestedAt != nil {
		t.Fatalf("stale operation changed target: %v", err)
	}
}

func TestFTPPortComparisonMatchesDecodedConfiguration(t *testing.T) {
	s := &StorageTargetService{registry: storageRclone.NewDefaultRegistry()}
	if _, err := s.mergeStorageCredentials("ftp", map[string]any{"password": "old"}, map[string]any{"port": "21", "password": "********"}, "plain"); err != nil {
		t.Fatal("default FTP port changed the connection")
	}
	stored := map[string]any{"port": float64(2121), "password": "saved"}
	for _, value := range []any{"2121", " 2121 ", 2121, float64(2121)} {
		next, err := s.mergeStorageCredentials("ftp", stored, map[string]any{"port": value, "password": "********"}, "")
		if err != nil || next["port"] != float64(2121) || next["password"] != "saved" {
			t.Fatalf("same FTP port treated as new: %v", err)
		}
	}
	for _, value := range []any{"0", "-1", "abc", "21.2", 65536, 21.2, true, nil} {
		if _, err := s.mergeStorageCredentials("ftp", nil, map[string]any{"port": value}, ""); err == nil {
			t.Fatalf("accepted port: %v", value)
		}
	}
	if _, err := s.mergeStorageCredentials("ftp", stored, map[string]any{"port": ""}, ""); err == nil {
		t.Fatal("silently reused credential after returning to default port")
	}
}
