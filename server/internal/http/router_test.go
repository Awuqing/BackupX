package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"backupx/server/internal/backup/retention"
	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/notify"
	"backupx/server/internal/repository"
	"backupx/server/internal/security"
	"backupx/server/internal/service"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	storageRclone "backupx/server/internal/storage/rclone"

	"github.com/pquerna/otp/totp"
	"gorm.io/gorm"
)

func TestSetupLoginAndProfileFlow(t *testing.T) {
	router, _ := newTestHTTPRouter(t)

	setupBody, _ := json.Marshal(map[string]string{
		"username":    "admin",
		"password":    "password-123",
		"displayName": "Admin",
	})
	setupRequest := httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBuffer(setupBody))
	setupRequest.Header.Set("Content-Type", "application/json")
	setupRecorder := httptest.NewRecorder()
	router.ServeHTTP(setupRecorder, setupRequest)

	if setupRecorder.Code != http.StatusOK {
		t.Fatalf("expected setup 200, got %d", setupRecorder.Code)
	}

	var setupResponse struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(setupRecorder.Body.Bytes(), &setupResponse); err != nil {
		t.Fatalf("unmarshal setup response: %v", err)
	}
	if setupResponse.Data.Token == "" {
		t.Fatalf("expected token in setup response")
	}
	if setupRecorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("setup response must not be cached")
	}

	profileRequest := httptest.NewRequest(http.MethodGet, "/api/auth/profile", nil)
	profileRequest.Header.Set("Authorization", "Bearer "+setupResponse.Data.Token)
	profileRecorder := httptest.NewRecorder()
	router.ServeHTTP(profileRecorder, profileRequest)

	if profileRecorder.Code != http.StatusOK {
		t.Fatalf("expected profile 200, got %d", profileRecorder.Code)
	}
}

func TestConcurrentSetupIssuesOneAdministratorSession(t *testing.T) {
	router, _ := newTestHTTPRouter(t)
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, name := range []string{"first", "second"} {
		go func() {
			body := bytes.NewBufferString(`{"username":"` + name + `","password":"example-setup-password","displayName":"Admin"}`)
			req := httptest.NewRequest(http.MethodPost, "/api/auth/setup", body)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			<-start
			router.ServeHTTP(rec, req)
			results <- rec
		}()
	}
	close(start)
	first, second := <-results, <-results
	if second.Code == http.StatusOK {
		first, second = second, first
	}
	if first.Code != http.StatusOK || second.Code != http.StatusConflict {
		t.Fatalf("setup statuses: %d, %d", first.Code, second.Code)
	}
	var session struct{ Data service.AuthPayload }
	if err := json.Unmarshal(first.Body.Bytes(), &session); err != nil || session.Data.Token == "" {
		t.Fatalf("missing admin token: %v", err)
	}
	if bytes.Contains(second.Body.Bytes(), []byte(`"token"`)) {
		t.Fatal("rejected initialization returned a token")
	}
	users := doAccountRequest(t, router, session.Data.Token, "GET", "/users", "", http.StatusOK)
	var accounts struct{ Data []service.UserSummary }
	if err := json.Unmarshal(users.Body.Bytes(), &accounts); err != nil || len(accounts.Data) != 1 ||
		session.Data.User == nil || accounts.Data[0].Username != session.Data.User.Username {
		t.Fatalf("administrator list does not match the issued session: %v", err)
	}
}

func TestTrustedDeviceCookieSkipsMFA(t *testing.T) {
	router, authService := newTestHTTPRouter(t)
	if _, err := authService.Setup(context.Background(), service.SetupInput{
		Username: "admin", Password: "password-123", DisplayName: "Admin",
	}); err != nil {
		t.Fatalf("Setup error: %v", err)
	}
	totpSetup, err := authService.PrepareTwoFactor(context.Background(), "1", service.TwoFactorSetupInput{
		CurrentPassword: "password-123",
	})
	if err != nil {
		t.Fatalf("PrepareTwoFactor error: %v", err)
	}
	enableCode, err := totp.GenerateCode(totpSetup.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateCode error: %v", err)
	}
	if _, err := authService.EnableTwoFactor(context.Background(), "1", service.EnableTwoFactorInput{Code: enableCode}); err != nil {
		t.Fatalf("EnableTwoFactor error: %v", err)
	}

	loginCode, err := totp.GenerateCode(totpSetup.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateCode login error: %v", err)
	}
	loginBody, _ := json.Marshal(map[string]any{
		"username":          "admin",
		"password":          "password-123",
		"twoFactorCode":     loginCode,
		"rememberDevice":    true,
		"trustedDeviceName": "test browser",
	})
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBuffer(loginBody))
	loginRequest.Header.Set("Content-Type", "application/json")
	loginRecorder := httptest.NewRecorder()
	router.ServeHTTP(loginRecorder, loginRequest)

	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("expected login 200, got %d: %s", loginRecorder.Code, loginRecorder.Body.String())
	}
	trustedCookie := findCookie(loginRecorder.Result().Cookies(), trustedDeviceCookieName)
	if trustedCookie == nil {
		t.Fatalf("expected trusted device cookie")
	}
	if !trustedCookie.HttpOnly {
		t.Fatalf("expected trusted device cookie to be HttpOnly")
	}
	if trustedCookie.Path != trustedDeviceCookiePath {
		t.Fatalf("expected trusted device cookie path %q, got %q", trustedDeviceCookiePath, trustedCookie.Path)
	}
	var loginResponse struct {
		Data struct {
			Token              string                       `json:"token"`
			TrustedDeviceToken string                       `json:"trustedDeviceToken"`
			TrustedDevice      *service.TrustedDeviceOutput `json:"trustedDevice"`
		} `json:"data"`
	}
	if err := json.Unmarshal(loginRecorder.Body.Bytes(), &loginResponse); err != nil {
		t.Fatalf("unmarshal login response: %v", err)
	}
	if loginResponse.Data.Token == "" || loginResponse.Data.TrustedDevice == nil {
		t.Fatalf("expected login token and trusted device metadata")
	}
	if loginResponse.Data.TrustedDeviceToken != "" {
		t.Fatalf("trusted device token should not be exposed in response body")
	}

	secondBody, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "password-123",
	})
	secondRequest := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBuffer(secondBody))
	secondRequest.Header.Set("Content-Type", "application/json")
	secondRequest.AddCookie(trustedCookie)
	secondRecorder := httptest.NewRecorder()
	router.ServeHTTP(secondRecorder, secondRequest)

	if secondRecorder.Code != http.StatusOK {
		t.Fatalf("expected trusted device login 200, got %d: %s", secondRecorder.Code, secondRecorder.Body.String())
	}

	other, err := authService.Login(context.Background(), service.LoginInput{
		Username: "admin", Password: "password-123", TwoFactorCode: loginCode,
		RememberDevice: true, TrustedDeviceName: "another browser",
	}, "127.0.0.1")
	if err != nil || other.TrustedDevice == nil {
		t.Fatalf("register another browser: %v", err)
	}
	deviceRequest := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/auth/trusted-devices"+path, bytes.NewBufferString(`{"currentPassword":"password-123"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+loginResponse.Data.Token)
		req.AddCookie(trustedCookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("trusted devices %s returned %d", method, rec.Code)
		}
		return rec
	}
	list := deviceRequest(http.MethodGet, "")
	var devices struct{ Data []service.TrustedDeviceOutput }
	if err := json.Unmarshal(list.Body.Bytes(), &devices); err != nil || len(devices.Data) != 2 {
		t.Fatalf("list trusted devices: %v", err)
	}
	for _, item := range devices.Data {
		if item.Current != (item.ID == loginResponse.Data.TrustedDevice.ID) {
			t.Fatal("incorrect current browser indicator")
		}
	}
	if bytes.Contains(list.Body.Bytes(), []byte(trustedCookie.Value)) || bytes.Contains(list.Body.Bytes(), []byte("tokenHash")) {
		t.Fatal("trusted device list exposed a credential")
	}
	removeOther := deviceRequest(http.MethodDelete, "/"+other.TrustedDevice.ID)
	if findCookie(removeOther.Result().Cookies(), trustedDeviceCookieName) != nil {
		t.Fatal("revoking another browser changed this browser's cookie")
	}
	removeHere := deviceRequest(http.MethodDelete, "/"+loginResponse.Data.TrustedDevice.ID)
	if cookie := findCookie(removeHere.Result().Cookies(), trustedDeviceCookieName); cookie == nil || cookie.MaxAge >= 0 {
		t.Fatal("revoking this browser should expire its cookie")
	}
}

func newTestHTTPRouter(t *testing.T) (http.Handler, *service.AuthService) {
	t.Helper()
	router, auth, _ := newTestHTTPRouterWithDB(t)
	return router, auth
}

func newTestHTTPRouterWithDB(t *testing.T) (http.Handler, *service.AuthService, *gorm.DB) {
	t.Helper()
	tempDir := t.TempDir()
	cfg := config.Config{
		Server:   config.ServerConfig{Host: "127.0.0.1", Port: 8340, Mode: "test"},
		Database: config.DatabaseConfig{Path: filepath.Join(tempDir, "backupx.db")},
		Security: config.SecurityConfig{JWTExpire: "24h"},
		Log:      config.LogConfig{Level: "error"},
	}

	log, err := logger.New(cfg.Log)
	if err != nil {
		t.Fatalf("logger.New error: %v", err)
	}
	db, err := database.Open(cfg.Database, log)
	if err != nil {
		t.Fatalf("database.Open error: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB error: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	userRepo := repository.NewUserRepository(db)
	systemConfigRepo := repository.NewSystemConfigRepository(db)
	resolved, err := service.ResolveSecurity(context.Background(), cfg.Security, systemConfigRepo)
	if err != nil {
		t.Fatalf("ResolveSecurity error: %v", err)
	}
	jwtManager := security.NewJWTManager(resolved.JWTSecret, time.Hour)
	authService := service.NewAuthService(userRepo, systemConfigRepo, jwtManager, security.NewLoginRateLimiter(5, time.Minute), codec.NewConfigCipher(resolved.EncryptionKey))
	systemService := service.NewSystemService(cfg, "test", time.Now().UTC())

	targets := repository.NewStorageTargetRepository(db)
	tasks := repository.NewBackupTaskRepository(db)
	records := repository.NewBackupRecordRepository(db)
	cipher := codec.NewConfigCipher(resolved.EncryptionKey)
	taskService := service.NewBackupTaskService(tasks, targets, cipher)
	nodes := repository.NewNodeRepository(db)
	taskService.SetNodeRepository(nodes)
	registry := storage.NewRegistry(storageRclone.NewLocalDiskFactory(), storageRclone.NewGoogleDriveFactory())
	storageService := service.NewStorageTargetService(targets, repository.NewOAuthSessionRepository(db), registry, cipher)
	execution := service.NewBackupExecutionService(tasks, records, targets, registry, nil, nil, retention.NewService(records, cipher.Key()), cipher, nil, tempDir, 1, 0, "")
	taskService.SetExecutionService(execution)
	storageService.SetBackupRecordRepository(records)
	audit := service.NewAuditService(repository.NewAuditLogRepository(db))
	audit.SetBackgroundRunner(syncAuditRunner{})
	notifications := service.NewNotificationService(repository.NewNotificationRepository(db), notify.NewRegistry(notify.NewWebhookNotifier(), notify.NewEmailNotifier()), cipher)
	authService.SetNotificationService(notifications)
	dashboard := service.NewDashboardService(tasks, records, targets)
	dashboard.SetClusterDependencies(nodes, "test")
	router := NewRouter(RouterDependencies{
		DB:                   db,
		ReportService:        service.NewReportService(tasks),
		TaskTemplateService:  service.NewTaskTemplateService(repository.NewTaskTemplateRepository(db), taskService),
		ApiKeyService:        service.NewApiKeyService(repository.NewApiKeyRepository(db)),
		UserService:          service.NewUserService(userRepo),
		AuditService:         audit,
		NotificationService:  notifications,
		SettingsService:      service.NewSettingsService(systemConfigRepo, cipher),
		StorageTargetService: storageService,
		BackupTaskService:    taskService,
		TaskExportService:    service.NewTaskExportService(taskService, tasks, targets, nodes),
		DashboardService:     dashboard,
		BackupRecordService:  service.NewBackupRecordService(records, execution, nil),
		RestoreService:       service.NewRestoreService(repository.NewRestoreRecordRepository(db), records, repository.NewReplicationRecordRepository(db), tasks, targets, nil, nil, nil, nil, cipher, nil, tempDir, 1),
		VerificationService:  service.NewVerificationService(repository.NewVerificationRecordRepository(db), records, tasks, targets, nil, nil, nil, cipher, tempDir, 1),
		ReplicationService:   service.NewReplicationService(repository.NewReplicationRecordRepository(db), records, targets, nil, nil, cipher, tempDir, 1),
		Config:               cfg,
		Version:              "test",
		Logger:               log,
		AuthService:          authService,
		SystemService:        systemService,
		JWTManager:           jwtManager,
		UserRepository:       userRepo,
		SystemConfigRepo:     systemConfigRepo,
	})
	return router, authService, db
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func TestSchedulePreviewIsAuthenticatedAndReadOnly(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(context.Background(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(body string, authorized bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/backup/tasks/schedule-preview", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if authorized {
			req.Header.Set("Authorization", "Bearer "+session.Token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := request("{}", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unexpected unauthenticated response: %d", rec.Code)
	}
	for _, bad := range []string{`{"cronExpr":"TZ=UTC"}`, `{"cronExpr":"0 1 30 2 *"}`, `{"maintenanceWindows":"days=bad,time=11:00-12:00"}`} {
		if rec := request(bad, true); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid input accepted: %s", bad)
		}
	}
	rec := request(`{"cronExpr":"0 2 * * *","maintenanceWindows":"time=10:00-20:00"}`, true)
	var result struct{ Data []service.ScheduledTrigger }
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK || len(result.Data) != 5 || !result.Data[0].OutsideWindow || !result.Data[4].At.After(result.Data[0].At) {
		t.Fatalf("unexpected schedule: %v %s", err, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/api/backup/tasks", nil)
	req.Header.Set("Authorization", "Bearer "+session.Token)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var list struct{ Data []service.BackupTaskSummary }
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || len(list.Data) != 0 {
		t.Fatalf("preview created a task: %v %d", err, rec.Code)
	}
}

func TestCreateDistinguishesOmittedEnabledFromExplicitFalse(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(context.Background(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	create := func(path string, body map[string]any, want bool) uint {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+session.Token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var result struct {
			Data struct {
				ID      uint
				Enabled bool
			}
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK || result.Data.ID == 0 || result.Data.Enabled != want {
			t.Fatalf("create %s enabled=%v: %d %s", path, want, rec.Code, rec.Body.String())
		}
		return result.Data.ID
	}
	id := create("/api/storage-targets", map[string]any{"type": "local_disk", "name": "local", "config": map[string]string{"basePath": t.TempDir()}}, true)
	create("/api/storage-targets", map[string]any{"type": "local_disk", "name": "paused", "enabled": false, "config": map[string]string{"basePath": t.TempDir()}}, false)
	task := map[string]any{"type": "file", "name": "scheduled", "sourcePath": t.TempDir(), "storageTargetId": id, "compression": "gzip", "retentionDays": 14, "maxBackups": 10}
	create("/api/backup/tasks", task, true)
	task["name"], task["enabled"] = "disabled", false
	create("/api/backup/tasks", task, false)
	for i, limits := range [][2]int{{30, 10}, {0, 0}, {7, 0}, {0, 4}} {
		task["name"] = []string{"defaults", "no-limits", "age-only", "count-only"}[i]
		delete(task, "retentionDays")
		delete(task, "maxBackups")
		if i != 0 {
			task["retentionDays"], task["maxBackups"] = limits[0], limits[1]
		}
		taskID := create("/api/backup/tasks", task, false)
		res := doAccountRequest(t, router, session.Token, "GET", "/backup/tasks/"+strconv.FormatUint(uint64(taskID), 10), "", 200)
		var result struct{ Data service.BackupTaskDetail }
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || result.Data.RetentionDays != limits[0] || result.Data.MaxBackups != limits[1] {
			t.Fatalf("changed policy %s: %d days, %d copies, %v", task["name"], result.Data.RetentionDays, result.Data.MaxBackups, err)
		}
	}
}

func TestBackupRecordPageValidationAndLegacyResponse(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(context.Background(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	request := func(path string, authorized bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/backup/records"+path, nil)
		if authorized {
			req.Header.Set("Authorization", "Bearer "+session.Token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	if rec := request("/page", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request: %d", rec.Code)
	}
	if rec := request("/conflicts", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous conflicts: %d", rec.Code)
	}
	for _, query := range []string{"taskId=0", "taskId=-1", "page=0", "page=x", "pageSize=101", "pageSize=0"} {
		if rec := request("/conflicts?"+query, true); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", query, rec.Code)
		}
	}
	conflicts := request("/conflicts?taskId=7&page=123", true)
	var audit struct{ Data service.ArchiveConflictPage }
	if err := json.Unmarshal(conflicts.Body.Bytes(), &audit); err != nil || conflicts.Code != http.StatusOK || audit.Data.Page != 1 || audit.Data.Items == nil || audit.Data.Total != 0 || conflicts.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected conflicts %v %s", err, conflicts.Body.String())
	}
	for _, query := range []string{"page=0", "page=x", "pageSize=101", "pageSize=-1", "taskId=0", "nodeId=-1", "nodeId=x", "nodeId=4294967296", "storageTargetId=x", "additionalTargetId=0", "additionalTargetId=bad", "status=bogus", "locked=maybe", "partial=maybe", "partial=true&status=running", "partial=true&status=failed", "backupKind=unknown", "dateFrom=2026-12-20T00:00:00Z&dateTo=2026-12-19T00:00:00Z"} {
		if rec := request("/page?"+query, true); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body.String())
		}
	}
	rec := request("/page?nodeId=0&status=success&locked=false&partial=true&backupKind=full&storageTargetId=2&additionalTargetId=3&q=test", true)
	var result struct{ Data service.BackupRecordPage }
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != http.StatusOK || result.Data.Page != 1 || result.Data.PageSize != 20 || result.Data.Items == nil || result.Data.Counts == nil {
		t.Fatalf("unexpected page: %v %s", err, rec.Body.String())
	}
	rec = request("?nodeId=3", true)
	var legacy struct{ Data []service.BackupRecordSummary }
	if err := json.Unmarshal(rec.Body.Bytes(), &legacy); err != nil || rec.Code != http.StatusOK || legacy.Data == nil {
		t.Fatalf("legacy list changed: %v %s", err, rec.Body.String())
	}
}
