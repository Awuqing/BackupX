package service

import (
	"context"
	"errors"
	"strings"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/security"
)

// UserService 管理账号（admin 专属）。
// 初始化阶段（无用户）由 AuthService.Setup 负责创建首个管理员，本服务从第二个用户开始。
type UserService struct {
	users repository.UserRepository
}

func NewUserService(users repository.UserRepository) *UserService {
	return &UserService{users: users}
}

// UserSummary 用户列表项（不含密码哈希）。
type UserSummary struct {
	ID                              uint   `json:"id"`
	Username                        string `json:"username"`
	DisplayName                     string `json:"displayName"`
	Email                           string `json:"email"`
	Phone                           string `json:"phone"`
	Role                            string `json:"role"`
	Disabled                        bool   `json:"disabled"`
	MFAEnabled                      bool   `json:"mfaEnabled"`
	TwoFactorEnabled                bool   `json:"twoFactorEnabled"`
	TwoFactorRecoveryCodesRemaining int    `json:"twoFactorRecoveryCodesRemaining"`
	WebAuthnEnabled                 bool   `json:"webAuthnEnabled"`
	WebAuthnCredentialCount         int    `json:"webAuthnCredentialCount"`
	TrustedDeviceCount              int    `json:"trustedDeviceCount"`
	EmailOTPEnabled                 bool   `json:"emailOtpEnabled"`
	SMSOTPEnabled                   bool   `json:"smsOtpEnabled"`
	CreatedAt                       string `json:"createdAt"`
}

// UserUpsertInput 创建/更新用户的输入。
type UserUpsertInput struct {
	Username    string `json:"username" binding:"required,min=3,max=64"`
	Password    string `json:"password" binding:"omitempty,min=8,max=128"`
	DisplayName string `json:"displayName" binding:"required,min=1,max=128"`
	Email       string `json:"email" binding:"omitempty,max=255"`
	Phone       string `json:"phone" binding:"omitempty,max=64"`
	Role        string `json:"role" binding:"required,oneof=admin operator viewer"`
	Disabled    bool   `json:"disabled"`
}

func (s *UserService) List(ctx context.Context) ([]UserSummary, error) {
	items, err := s.users.List(ctx)
	if err != nil {
		return nil, apperror.Internal("USER_LIST_FAILED", "无法获取用户列表", err)
	}
	result := make([]UserSummary, 0, len(items))
	for i := range items {
		result = append(result, toUserSummary(&items[i]))
	}
	return result, nil
}

func (s *UserService) Create(ctx context.Context, input UserUpsertInput) (*UserSummary, error) {
	if !model.IsValidRole(input.Role) {
		return nil, apperror.BadRequest("USER_INVALID", "非法的角色", nil)
	}
	if err := validateAccountInput(input.Username, input.DisplayName, input.Password, true); err != nil {
		return nil, err
	}
	existing, err := s.users.FindByUsername(ctx, strings.TrimSpace(input.Username))
	if err != nil {
		return nil, apperror.Internal("USER_LOOKUP_FAILED", "无法校验用户名", err)
	}
	if existing != nil {
		return nil, apperror.Conflict("USER_USERNAME_EXISTS", "用户名已存在", nil)
	}
	hash, err := security.HashPassword(input.Password)
	if err != nil {
		return nil, apperror.Internal("USER_HASH_FAILED", "无法处理密码", err)
	}
	user := &model.User{
		Username:     strings.TrimSpace(input.Username),
		PasswordHash: hash,
		DisplayName:  strings.TrimSpace(input.DisplayName),
		Email:        strings.TrimSpace(input.Email),
		Phone:        strings.TrimSpace(input.Phone),
		Role:         input.Role,
		Disabled:     input.Disabled,
	}
	if err := s.users.Create(ctx, user); err != nil {
		return nil, apperror.Internal("USER_CREATE_FAILED", "无法创建用户", err)
	}
	summary := toUserSummary(user)
	return &summary, nil
}

func (s *UserService) Update(ctx context.Context, id uint, input UserUpsertInput) (*UserSummary, error) {
	existing, err := s.users.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("USER_GET_FAILED", "无法获取用户", err)
	}
	if existing == nil {
		return nil, apperror.New(404, "USER_NOT_FOUND", "用户不存在", nil)
	}
	if !model.IsValidRole(input.Role) {
		return nil, apperror.BadRequest("USER_INVALID", "非法的角色", nil)
	}
	if err := validateAccountInput(input.Username, input.DisplayName, input.Password, false); err != nil {
		return nil, err
	}
	// 校验用户名冲突
	if strings.TrimSpace(input.Username) != existing.Username {
		dup, err := s.users.FindByUsername(ctx, strings.TrimSpace(input.Username))
		if err != nil {
			return nil, apperror.Internal("USER_LOOKUP_FAILED", "无法校验用户名", err)
		}
		if dup != nil {
			return nil, apperror.Conflict("USER_USERNAME_EXISTS", "用户名已存在", nil)
		}
	}
	if input.Disabled || input.Role != model.UserRoleAdmin {
		if err := s.allowRemovingAdmin(ctx, existing); err != nil {
			return nil, err
		}
	}
	if address := strings.TrimSpace(input.Email); existing.EmailOTPEnabled && address != "" && address != strings.TrimSpace(existing.Email) && !validOTPEmail(address) {
		return nil, apperror.BadRequest("AUTH_EMAIL_INVALID", "登录验证码需要单个有效邮箱地址", nil)
	}
	if phone := strings.TrimSpace(input.Phone); existing.SMSOTPEnabled && phone != "" && phone != strings.TrimSpace(existing.Phone) && !validOTPPhone(phone) {
		return nil, apperror.BadRequest("AUTH_PHONE_INVALID", "登录验证码需要单个手机号", nil)
	}
	passwordChanged := input.Password != ""
	identityChanged := strings.TrimSpace(input.Username) != existing.Username || input.Role != existing.Role || input.Disabled != existing.Disabled
	if passwordChanged || identityChanged {
		existing.SessionVersion++
	}
	disabledChanged := input.Disabled && !existing.Disabled
	emailChanged := strings.TrimSpace(input.Email) != strings.TrimSpace(existing.Email)
	phoneChanged := strings.TrimSpace(input.Phone) != strings.TrimSpace(existing.Phone)
	existing.Username = strings.TrimSpace(input.Username)
	existing.DisplayName = strings.TrimSpace(input.DisplayName)
	existing.Email = strings.TrimSpace(input.Email)
	existing.Phone = strings.TrimSpace(input.Phone)
	existing.Role = input.Role
	existing.Disabled = input.Disabled
	if passwordChanged {
		hash, err := security.HashPassword(input.Password)
		if err != nil {
			return nil, apperror.Internal("USER_HASH_FAILED", "无法处理密码", err)
		}
		existing.PasswordHash = hash
		existing.TrustedDevices = ""
		existing.OutOfBandOTPCiphertext = ""
		existing.WebAuthnChallengeCiphertext = ""
	}
	if strings.TrimSpace(existing.Email) == "" && existing.EmailOTPEnabled {
		existing.EmailOTPEnabled = false
		existing.OutOfBandOTPCiphertext = ""
	}
	if strings.TrimSpace(existing.Phone) == "" && existing.SMSOTPEnabled {
		existing.SMSOTPEnabled = false
		existing.OutOfBandOTPCiphertext = ""
	}
	if emailChanged || phoneChanged {
		existing.OutOfBandOTPCiphertext = ""
	}
	if disabledChanged {
		existing.TrustedDevices = ""
		existing.OutOfBandOTPCiphertext = ""
		existing.WebAuthnChallengeCiphertext = ""
	}
	clearTrustedDevicesIfMFAOff(existing)
	if err := s.users.Update(ctx, existing); err != nil {
		if errors.Is(err, repository.ErrUserChanged) {
			return nil, userChanged()
		}
		return nil, apperror.Internal("USER_UPDATE_FAILED", "无法更新用户", err)
	}
	summary := toUserSummary(existing)
	return &summary, nil
}

func (s *UserService) Delete(ctx context.Context, id uint) error {
	existing, err := s.users.FindByID(ctx, id)
	if err != nil {
		return apperror.Internal("USER_GET_FAILED", "无法获取用户", err)
	}
	if existing == nil {
		return apperror.New(404, "USER_NOT_FOUND", "用户不存在", nil)
	}
	if err := s.allowRemovingAdmin(ctx, existing); err != nil {
		return err
	}
	if err := s.users.Delete(ctx, id); err != nil {
		if errors.Is(err, repository.ErrUserChanged) {
			return userChanged()
		}
		return apperror.Internal("USER_DELETE_FAILED", "无法删除用户", err)
	}
	return nil
}

func userChanged() error {
	return apperror.Conflict("USER_CHANGED", "账号或管理员状态已变更，请刷新后重试", nil)
}

func (s *UserService) allowRemovingAdmin(ctx context.Context, existing *model.User) error {
	if existing.Role != model.UserRoleAdmin || existing.Disabled {
		return nil
	}
	count, err := s.users.CountByRole(ctx, model.UserRoleAdmin)
	if err != nil {
		return apperror.Internal("USER_COUNT_FAILED", "无法统计管理员数量", err)
	}
	if count <= 1 {
		return apperror.BadRequest("USER_LAST_ADMIN", "请至少保留一个已启用的管理员账号", nil)
	}
	return nil
}

// RevokeSessions 结束交互式登录和可信设备授权，保留密码、已配置的 MFA 和独立 API Key。
func (s *UserService) RevokeSessions(ctx context.Context, id uint) (*UserSummary, error) {
	user, err := s.users.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("USER_GET_FAILED", "无法获取用户", err)
	}
	if user == nil {
		return nil, apperror.New(404, "USER_NOT_FOUND", "用户不存在", nil)
	}
	user.SessionVersion++
	user.TrustedDevices = ""
	user.OutOfBandOTPCiphertext = ""
	user.WebAuthnChallengeCiphertext = ""
	if err := s.users.Update(ctx, user); err != nil {
		if errors.Is(err, repository.ErrUserChanged) {
			return nil, userChanged()
		}
		return nil, apperror.Internal("USER_REVOKE_FAILED", "无法结束登录", err)
	}
	summary := toUserSummary(user)
	return &summary, nil
}

func (s *UserService) ResetTwoFactor(ctx context.Context, id uint) (*UserSummary, error) {
	existing, err := s.users.FindByID(ctx, id)
	if err != nil {
		return nil, apperror.Internal("USER_GET_FAILED", "无法获取用户", err)
	}
	if existing == nil {
		return nil, apperror.New(404, "USER_NOT_FOUND", "用户不存在", nil)
	}
	existing.SessionVersion++
	existing.TwoFactorEnabled = false
	existing.TwoFactorSecretCiphertext = ""
	existing.TwoFactorRecoveryCodeHashes = ""
	existing.WebAuthnCredentials = ""
	existing.WebAuthnChallengeCiphertext = ""
	existing.TrustedDevices = ""
	existing.EmailOTPEnabled = false
	existing.SMSOTPEnabled = false
	existing.OutOfBandOTPCiphertext = ""
	if err := s.users.Update(ctx, existing); err != nil {
		return nil, apperror.Internal("USER_2FA_RESET_FAILED", "无法重置 MFA", err)
	}
	summary := toUserSummary(existing)
	return &summary, nil
}

func toUserSummary(u *model.User) UserSummary {
	return UserSummary{
		ID:                              u.ID,
		Username:                        u.Username,
		DisplayName:                     u.DisplayName,
		Email:                           u.Email,
		Phone:                           u.Phone,
		Role:                            u.Role,
		Disabled:                        u.Disabled,
		MFAEnabled:                      userMFAEnabled(u),
		TwoFactorEnabled:                u.TwoFactorEnabled,
		TwoFactorRecoveryCodesRemaining: recoveryCodeRemainingCount(u),
		WebAuthnEnabled:                 webAuthnCredentialCount(u) > 0,
		WebAuthnCredentialCount:         webAuthnCredentialCount(u),
		TrustedDeviceCount:              trustedDeviceCount(u),
		EmailOTPEnabled:                 u.EmailOTPEnabled,
		SMSOTPEnabled:                   u.SMSOTPEnabled,
		CreatedAt:                       u.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}
