package service

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/security"
	"backupx/server/internal/storage"
	"backupx/server/internal/storage/codec"
	"golang.org/x/oauth2"
	googleoauth "golang.org/x/oauth2/google"
	goauth2api "google.golang.org/api/oauth2/v2"
	"google.golang.org/api/option"
)

type GoogleDriveAuthStartInput struct {
	Subject           string
	TargetID          *uint
	ExpectedUpdatedAt *time.Time
	Name              string
	Description       *string
	Enabled           *bool
	QuotaBytes        *int64
	ClientID          string
	ClientSecret      string
	FolderID          *string
}

type GoogleDriveAuthCompleteInput struct {
	Subject string `json:"-"`
	State   string `json:"state" binding:"required"`
	Code    string `json:"code" binding:"required"`
}

type GoogleDriveAuthStartResult struct {
	FlowID           string    `json:"flowId"`
	AuthorizationURL string    `json:"authorizationUrl"`
	State            string    `json:"state"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

type googleDriveOAuthDraft struct {
	FlowID            string     `json:"flowId"`
	Verifier          string     `json:"verifier"`
	ExpectedUpdatedAt *time.Time `json:"expectedUpdatedAt,omitempty"`
	QuotaBytes        int64      `json:"quotaBytes"`
	Subject           string     `json:"subject"`
	TargetID          *uint      `json:"targetId"`
	Name              string     `json:"name"`
	Description       string     `json:"description"`
	Enabled           bool       `json:"enabled"`
	ClientID          string     `json:"clientId"`
	ClientSecret      string     `json:"clientSecret"`
	FolderID          string     `json:"folderId"`
	RedirectURI       string     `json:"redirectUri"`
}

func (draft *googleDriveOAuthDraft) oauthConfig() *oauth2.Config {
	return &oauth2.Config{
		ClientID: draft.ClientID, ClientSecret: draft.ClientSecret, RedirectURL: draft.RedirectURI,
		Endpoint: googleoauth.Endpoint, Scopes: []string{"https://www.googleapis.com/auth/drive"},
	}
}

func (s *StorageTargetService) StartGoogleDriveOAuth(ctx context.Context, input GoogleDriveAuthStartInput, origin string) (*GoogleDriveAuthStartResult, error) {
	if input.Subject == "" {
		return nil, apperror.Unauthorized("AUTH_REQUIRED", "请先登录", nil)
	}
	origin = normalizeOrigin(origin)
	if origin == "" {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_ORIGIN_REQUIRED", "无法确定 Google Drive 回调地址", nil)
	}
	draft, err := s.buildGoogleDriveDraft(ctx, input, origin)
	if err != nil {
		return nil, err
	}
	// 只向同源标签页发送完成通知。关联标识与 OAuth state 及 PKCE 参数相互独立。
	draft.FlowID, err = security.GenerateSecret(18)
	if err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_FLOW_FAILED", "无法生成授权标识", err)
	}
	draft.Subject = input.Subject
	draft.Verifier = oauth2.GenerateVerifier()
	payload, err := s.cipher.EncryptJSON(draft)
	if err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_ENCRYPT_FAILED", "无法创建授权会话", err)
	}
	state, err := security.GenerateSecret(24)
	if err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_STATE_FAILED", "无法生成授权状态", err)
	}
	now := time.Now().UTC()
	if err := s.oauthSessions.DeleteExpired(ctx, now); err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_SESSION_FAILED", "无法清理过期的授权会话", err)
	}
	expiresAt := now.Add(10 * time.Minute)
	session := &model.OAuthSession{ProviderType: storage.TypeGoogleDrive, State: state, PayloadCiphertext: payload, TargetID: input.TargetID, ExpiresAt: expiresAt}
	if err := s.oauthSessions.Create(ctx, session); err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_SESSION_FAILED", "无法创建授权会话", err)
	}
	oauthCfg := draft.oauthConfig()
	url := oauthCfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.S256ChallengeOption(draft.Verifier), oauth2.SetAuthURLParam("prompt", "consent"))
	return &GoogleDriveAuthStartResult{FlowID: draft.FlowID, AuthorizationURL: url, State: state, ExpiresAt: expiresAt}, nil
}

// CancelGoogleDriveOAuth 与换取令牌竞争同一份授权。只撤销未被使用的链接，不修改现有存储。
func (s *StorageTargetService) CancelGoogleDriveOAuth(ctx context.Context, subject, state string) error {
	_, err := s.claimGoogleDriveDraft(ctx, subject, state)
	return err
}

func (s *StorageTargetService) claimGoogleDriveDraft(ctx context.Context, subject, state string) (*googleDriveOAuthDraft, error) {
	session, err := s.oauthSessions.FindByState(ctx, strings.TrimSpace(state))
	if err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_SESSION_FAILED", "无法读取授权会话", err)
	}
	if session == nil || session.ProviderType != storage.TypeGoogleDrive || session.UsedAt != nil || !time.Now().UTC().Before(session.ExpiresAt) {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_STATE_INVALID", "Google Drive 授权状态无效或已过期", nil)
	}
	var draft googleDriveOAuthDraft
	if err := s.cipher.DecryptJSON(session.PayloadCiphertext, &draft); err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_DECRYPT_FAILED", "无法读取授权会话内容", err)
	}
	if draft.Subject == "" || draft.Subject != subject {
		return nil, apperror.Forbidden("STORAGE_GOOGLE_OAUTH_SUBJECT_MISMATCH", "请使用发起授权的账号重新授权", nil)
	}
	if draft.Verifier == "" || (session.TargetID == nil) != (draft.TargetID == nil) || (draft.TargetID != nil && *draft.TargetID != *session.TargetID) {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_STATE_INVALID", "Google Drive 授权目标已失效", nil)
	}
	claimed, err := s.oauthSessions.Claim(ctx, session, time.Now())
	if err != nil {
		return nil, apperror.Internal("STORAGE_GOOGLE_OAUTH_SESSION_FAILED", "无法领取 Google Drive 授权会话", err)
	}
	if !claimed {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_STATE_INVALID", "Google Drive 授权状态无效或已过期", nil)
	}
	return &draft, nil
}

func (s *StorageTargetService) CompleteGoogleDriveOAuth(ctx context.Context, input GoogleDriveAuthCompleteInput) (*StorageTargetDetail, error) {
	if strings.TrimSpace(input.State) == "" || strings.TrimSpace(input.Code) == "" {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_INVALID", "Google Drive 回调参数不合法", nil)
	}
	draft, err := s.claimGoogleDriveDraft(ctx, input.Subject, input.State)
	if err != nil {
		return nil, err
	}
	// 授权页面可能停留数分钟。交换令牌前检查一次，最终更新仍由数据库比较版本。
	if draft.TargetID != nil {
		current, err := s.targets.FindByID(ctx, *draft.TargetID)
		if err != nil {
			return nil, apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
		}
		if current == nil || draft.ExpectedUpdatedAt == nil || !current.UpdatedAt.Equal(*draft.ExpectedUpdatedAt) {
			return nil, storageTargetChanged()
		}
	}
	oauthCfg := draft.oauthConfig()
	token, err := oauthCfg.Exchange(ctx, strings.TrimSpace(input.Code), oauth2.VerifierOption(draft.Verifier))
	if err != nil {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_EXCHANGE_FAILED", "Google Drive 授权码换取失败，请重新授权", nil)
	}
	if strings.TrimSpace(token.RefreshToken) == "" {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_REFRESH_TOKEN_MISSING", "未获取到 Google Drive refresh token，请重新授权", nil)
	}
	configMap := map[string]any{
		"clientId":     draft.ClientID,
		"clientSecret": draft.ClientSecret,
		"refreshToken": token.RefreshToken,
		"folderId":     draft.FolderID,
		"redirectUri":  draft.RedirectURI,
	}
	payload := StorageTargetUpsertInput{
		Name: draft.Name, Type: storage.TypeGoogleDrive, Description: draft.Description, Enabled: draft.Enabled, Config: configMap,
		ExpectedUpdatedAt: draft.ExpectedUpdatedAt, QuotaBytes: draft.QuotaBytes,
	}
	var detail *StorageTargetDetail
	if draft.TargetID != nil {
		detail, err = s.Update(ctx, *draft.TargetID, payload)
	} else {
		detail, err = s.Create(ctx, payload)
	}
	if err != nil {
		return nil, err
	}
	detail.OAuthFlowID = draft.FlowID
	return detail, nil
}

func (s *StorageTargetService) GoogleDriveProfile(ctx context.Context, id uint) (map[string]any, error) {
	detail, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if detail.Type != storage.TypeGoogleDrive {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_DRIVE_TYPE_MISMATCH", "目标不是 Google Drive 存储类型", nil)
	}
	stored, err := s.targets.FindByID(ctx, id)
	if err != nil || stored == nil {
		return nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", err)
	}
	var cfg storage.GoogleDriveConfig
	if err := s.cipher.DecryptJSON(stored.ConfigCiphertext, &cfg); err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_DECRYPT_FAILED", "无法解密存储目标配置", err)
	}
	cfg = cfg.Normalize()
	oauthCfg := &oauth2.Config{ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret, Endpoint: googleoauth.Endpoint, RedirectURL: cfg.RedirectURL, Scopes: []string{"https://www.googleapis.com/auth/drive"}}
	tokenSource := oauthCfg.TokenSource(ctx, &oauth2.Token{RefreshToken: cfg.RefreshToken, Expiry: time.Now().Add(-time.Hour)})
	client, err := goauth2api.NewService(ctx, option.WithTokenSource(tokenSource))
	if err != nil {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_PROFILE_FAILED", "无法获取 Google Drive 用户信息", nil)
	}
	userInfo, err := client.Userinfo.Get().Do()
	if err != nil {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_PROFILE_FAILED", "无法获取 Google Drive 用户信息", nil)
	}
	return map[string]any{"email": userInfo.Email, "name": userInfo.Name, "picture": userInfo.Picture}, nil
}

func (s *StorageTargetService) buildGoogleDriveDraft(ctx context.Context, input GoogleDriveAuthStartInput, origin string) (*googleDriveOAuthDraft, error) {
	draft := &googleDriveOAuthDraft{
		TargetID:     input.TargetID,
		Name:         strings.TrimSpace(input.Name),
		Enabled:      input.Enabled == nil || *input.Enabled,
		ClientID:     strings.TrimSpace(input.ClientID),
		ClientSecret: strings.TrimSpace(input.ClientSecret),
		RedirectURI:  strings.TrimRight(origin, "/") + "/storage-targets/google-drive/callback",
	}
	if input.Description != nil {
		draft.Description = strings.TrimSpace(*input.Description)
	}
	if input.FolderID != nil {
		draft.FolderID = strings.TrimSpace(*input.FolderID)
	}
	if input.QuotaBytes != nil {
		draft.QuotaBytes = *input.QuotaBytes
	}
	if input.TargetID == nil {
		if draft.Name == "" || draft.ClientID == "" || draft.ClientSecret == "" || codec.IsMaskedString(draft.ClientID) || codec.IsMaskedString(draft.ClientSecret) {
			return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_INVALID", "Google Drive 授权参数不完整", nil)
		}
		return draft, nil
	}
	existing, err := s.targets.FindByID(ctx, *input.TargetID)
	if err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_GET_FAILED", "无法获取存储目标详情", err)
	}
	if existing == nil {
		return nil, apperror.New(http.StatusNotFound, "STORAGE_TARGET_NOT_FOUND", "存储目标不存在", fmt.Errorf("storage target %d not found", *input.TargetID))
	}
	if input.ExpectedUpdatedAt != nil && !existing.UpdatedAt.Equal(*input.ExpectedUpdatedAt) {
		return nil, storageTargetChanged()
	}
	draft.ExpectedUpdatedAt = &existing.UpdatedAt
	if input.QuotaBytes == nil {
		draft.QuotaBytes = existing.QuotaBytes
	}
	if input.Enabled == nil {
		draft.Enabled = existing.Enabled
	}
	if existing.Type != storage.TypeGoogleDrive {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_DRIVE_TYPE_MISMATCH", "目标不是 Google Drive 存储类型", nil)
	}
	var cfg storage.GoogleDriveConfig
	if err := s.cipher.DecryptJSON(existing.ConfigCiphertext, &cfg); err != nil {
		return nil, apperror.Internal("STORAGE_TARGET_DECRYPT_FAILED", "无法解密存储目标配置", err)
	}
	cfg = cfg.Normalize()
	if draft.Name == "" {
		draft.Name = existing.Name
	}
	if input.Description == nil {
		draft.Description = existing.Description
	}
	if draft.ClientID == "" || codec.IsMaskedString(draft.ClientID) {
		draft.ClientID = cfg.ClientID
	}
	if draft.ClientSecret == "" || codec.IsMaskedString(draft.ClientSecret) {
		if draft.ClientID != cfg.ClientID {
			return nil, apperror.BadRequest("STORAGE_CREDENTIAL_REQUIRED", "Google Drive 客户端已变更，请重新输入客户端密钥", nil)
		}
		draft.ClientSecret = cfg.ClientSecret
	}
	if input.FolderID == nil {
		draft.FolderID = cfg.FolderID
	}
	if draft.Name == "" || draft.ClientID == "" || draft.ClientSecret == "" {
		return nil, apperror.BadRequest("STORAGE_GOOGLE_OAUTH_INVALID", "Google Drive 授权参数不完整", nil)
	}
	return draft, nil
}

func normalizeOrigin(origin string) string {
	value := strings.TrimSpace(origin)
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || strings.ContainsAny(value, "?#") {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
