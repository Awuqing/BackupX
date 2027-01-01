package http

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/notify"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func managementDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := database.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "management.db")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

// Cancel after dispatch, so the actual SQLite repositories return an error
// and the handler must not respond with an empty list or a successful save.
func TestHTTPManagementCanceledQueries(t *testing.T) {
	_, authService := newTestHTTPRouter(t)
	db := managementDatabase(t)
	auth := NewAuthHandler(authService)
	users := NewUserHandler(service.NewUserService(repository.NewUserRepository(db)), nil)
	keys := NewApiKeyHandler(service.NewApiKeyService(repository.NewApiKeyRepository(db)), nil)
	nodes := NewNodeHandler(service.NewNodeService(repository.NewNodeRepository(db), "test"), nil, nil, nil, "")
	cipher := codec.NewConfigCipher("local-test-cancellation")
	channels := NewNotificationHandler(service.NewNotificationService(repository.NewNotificationRepository(db), notify.NewRegistry(), cipher), nil)
	taskRepo := repository.NewBackupTaskRepository(db)
	targetRepo := repository.NewStorageTargetRepository(db)
	recordRepo := repository.NewBackupRecordRepository(db)
	taskService := service.NewBackupTaskService(taskRepo, targetRepo, cipher)
	targets := NewStorageTargetHandler(service.NewStorageTargetService(targetRepo, repository.NewOAuthSessionRepository(db), storage.NewRegistry(storageRclone.NewLocalDiskFactory()), cipher), nil)
	tasks := NewBackupTaskHandler(taskService, nil)
	exports := NewTaskExportHandler(service.NewTaskExportService(taskService, taskRepo, targetRepo, repository.NewNodeRepository(db)), nil)
	backups := NewBackupRecordHandler(service.NewBackupRecordService(recordRepo, nil, nil), nil, nil)
	replicaRepo := repository.NewReplicationRecordRepository(db)
	restores := NewRestoreRecordHandler(service.NewRestoreService(repository.NewRestoreRecordRepository(db), recordRepo, replicaRepo, taskRepo, targetRepo, nil, nil, nil, nil, cipher, nil, t.TempDir(), 1), nil)
	checks := NewVerificationHandler(service.NewVerificationService(repository.NewVerificationRecordRepository(db), recordRepo, taskRepo, targetRepo, nil, nil, nil, cipher, t.TempDir(), 1), nil)
	replicas := NewReplicationHandler(service.NewReplicationService(replicaRepo, recordRepo, targetRepo, nil, nil, cipher, t.TempDir(), 1), nil)

	const user = `{"username":"member","displayName":"Member","password":"temporary-test","role":"viewer"}`
	const target = `{"type":"local_disk","name":"archive","config":{}}`
	const channel = `{"type":"email","name":"mail","config":{}}`
	for _, tc := range []struct {
		name       string
		handle     gin.HandlerFunc
		body, code string
	}{
		{"setup status", auth.SetupStatus, "", "AUTH_STATUS_FAILED"},
		{"setup", auth.Setup, user, "AUTH_STATUS_FAILED"},
		{"login", auth.Login, user, "AUTH_LOOKUP_FAILED"},
		{"profile", auth.Profile, "", "AUTH_LOOKUP_FAILED"},
		{"OTP lookup", auth.SendLoginOTP, `{"username":"member","password":"temporary-test","channel":"sms"}`, "AUTH_LOOKUP_FAILED"},
		{"users", users.List, "", "USER_LIST_FAILED"},
		{"create user", users.Create, user, "USER_LOOKUP_FAILED"},
		{"update user", users.Update, user, "USER_GET_FAILED"},
		{"delete user", users.Delete, "", "USER_GET_FAILED"},
		{"revoke sessions", users.RevokeSessions, "", "USER_GET_FAILED"},
		{"reset MFA", users.ResetTwoFactor, "", "USER_GET_FAILED"},
		{"keys", keys.List, "", "API_KEY_LIST_FAILED"},
		{"create key", keys.Create, `{"name":"export","role":"viewer"}`, "API_KEY_CREATE_FAILED"},
		{"revoke key", keys.Revoke, "", "API_KEY_GET_FAILED"},
		{"toggle key", keys.Toggle, `{"disabled":true}`, "API_KEY_GET_FAILED"},
		{"nodes", nodes.List, "", "INTERNAL_ERROR"},
		{"notifications", channels.List, "", "NOTIFICATION_LIST_FAILED"},
		{"notification", channels.Get, "", "NOTIFICATION_GET_FAILED"},
		{"create notification", channels.Create, channel, "NOTIFICATION_LOOKUP_FAILED"},
		{"update notification", channels.Update, channel, "NOTIFICATION_GET_FAILED"},
		{"delete notification", channels.Delete, "", "NOTIFICATION_GET_FAILED"},
		{"test notification", channels.TestSaved, "", "NOTIFICATION_GET_FAILED"},
		{"assign OTP", channels.SetLoginOTP, `{"enabled":true,"previousId":0,"expectedUpdatedAt":"2025-01-01T00:00:00Z"}`, "NOTIFICATION_GET_FAILED"},
		{"storage", targets.List, "", "STORAGE_TARGET_LIST_FAILED"},
		{"target", targets.Get, "", "STORAGE_TARGET_GET_FAILED"},
		{"target usage", targets.GetUsage, "", "STORAGE_TARGET_GET_FAILED"},
		{"create target", targets.Create, target, "STORAGE_TARGET_LOOKUP_FAILED"},
		{"update target", targets.Update, target, "STORAGE_TARGET_GET_FAILED"},
		{"star target", targets.ToggleStar, "", "STORAGE_TARGET_UPDATE_FAILED"},
		{"preview removal", targets.PreviewRemoval, "", "STORAGE_TARGET_REF_CHECK_FAILED"},
		{"delete target", targets.Delete, "", "STORAGE_TARGET_GET_FAILED"},
		{"test target", targets.TestSavedConnection, "", "STORAGE_TARGET_GET_FAILED"},
		{"cancel draft", targets.CancelGoogleDriveOAuth, `{"state":"pending"}`, "STORAGE_GOOGLE_OAUTH_SESSION_FAILED"},
		{"tasks", tasks.List, "", "BACKUP_TASK_LIST_FAILED"},
		{"task tags", tasks.ListTags, "", "BACKUP_TASK_TAG_LIST_FAILED"},
		{"task export", exports.Export, "", "TASK_EXPORT_LIST_FAILED"},
		{"backups", backups.List, "", "BACKUP_RECORD_LIST_FAILED"},
		{"restores", restores.List, "", "RESTORE_RECORD_LIST_FAILED"},
		{"verifications", checks.List, "", "VERIFY_RECORD_LIST_FAILED"},
		{"replications", replicas.List, "", "REPLICATION_LIST_FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequestWithContext(ctx, "POST", "https://backup.test/api/", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Params = gin.Params{{Key: "id", Value: "2"}}
			c.Set(contextUserSubjectKey, "1")
			c.Set(contextAuthSubjectKey, "user:1")
			tc.handle(c)
			var reply struct{ Code string }
			if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || rec.Code != 500 || reply.Code != tc.code {
				t.Fatalf("got %d %s, want 500 %s: %v", rec.Code, reply.Code, tc.code, err)
			}
		})
	}
}
