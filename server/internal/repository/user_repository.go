package repository

import (
	"context"
	"errors"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type UserRepository interface {
	Count(context.Context) (int64, error)
	CountByRole(context.Context, string) (int64, error)
	Create(context.Context, *model.User) error
	CreateInitialAdmin(context.Context, *model.User) (bool, error)
	Update(context.Context, *model.User) error
	Delete(context.Context, uint) error
	List(context.Context) ([]model.User, error)
	FindByUsername(context.Context, string) (*model.User, error)
	FindByID(context.Context, uint) (*model.User, error)
	SessionActive(context.Context, uint, string, string, uint64) (bool, error)
}

type GormUserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *GormUserRepository {
	return &GormUserRepository{db: db}
}

func (r *GormUserRepository) Count(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.User{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// SessionActive 只匹配会话所需字段，不把密码和 MFA 数据带入请求鉴权。
func (r *GormUserRepository) SessionActive(ctx context.Context, id uint, username, role string, version uint64) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Where("id = ? AND disabled = ? AND username = ? AND role = ? AND session_version = ?", id, false, username, role, version).
		Count(&count).Error
	return count == 1, err
}

// CountByRole 按角色统计启用（非 disabled）用户数。用于防止删除最后一个 admin。
func (r *GormUserRepository) CountByRole(ctx context.Context, role string) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.User{}).
		Where("role = ? AND disabled = ?", role, false).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// List 按创建时间升序返回所有用户。
func (r *GormUserRepository) List(ctx context.Context) ([]model.User, error) {
	var items []model.User
	if err := r.db.WithContext(ctx).Order("created_at asc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

var ErrUserChanged = errors.New("user changed or last enabled administrator")

// 和停用、降级或删除写入放在同一条语句中，避免两个管理员同时失去访问权。
func keepEnabledAdmin(query *gorm.DB, id uint) *gorm.DB {
	return query.Where("(role <> ? OR disabled = ? OR EXISTS (SELECT 1 FROM users AS other WHERE other.id <> ? AND other.role = ? AND other.disabled = ?))",
		model.UserRoleAdmin, true, id, model.UserRoleAdmin, false)
}

func checkUserWrite(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrUserChanged
	}
	return nil
}

func (r *GormUserRepository) Delete(ctx context.Context, id uint) error {
	return checkUserWrite(keepEnabledAdmin(r.db.WithContext(ctx), id).Where("id = ?", id).Delete(&model.User{}))
}

func (r *GormUserRepository) Create(ctx context.Context, user *model.User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

// 初始化状态的读取和密码计算之间可能有其他请求完成初始化。把最终检查与写入
// 放在同一条 SQLite 语句中，只有真正插入首个账号的请求才能签发登录凭据。
func (r *GormUserRepository) CreateInitialAdmin(ctx context.Context, user *model.User) (bool, error) {
	now := r.db.NowFunc()
	var inserted model.User
	result := r.db.WithContext(ctx).Raw(`
		INSERT INTO users (username, password_hash, display_name, role, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)
		RETURNING *`,
		user.Username, user.PasswordHash, user.DisplayName, model.UserRoleAdmin, now, now).Scan(&inserted)
	if result.Error != nil || result.RowsAffected == 0 {
		return false, result.Error
	}
	*user = inserted
	return true, nil
}

func (r *GormUserRepository) Update(ctx context.Context, user *model.User) error {
	// 登录和账户管理都会更新用户，不能用旧的 MFA 快照覆盖新的权限或恢复已删除的用户。
	query := r.db.WithContext(ctx).Model(user).Where("id = ? AND updated_at = ?", user.ID, user.UpdatedAt)
	// 新增邮件或短信验证须和投递渠道的存在性在同一语句校验，避免刚好与解绑交错。
	// 已启用的旧账号仍允许修改资料、绑定其他验证方式并完成升级。
	if user.EmailOTPEnabled {
		query = query.Where("(email_otp_enabled = ? OR EXISTS (SELECT 1 FROM notifications WHERE type = ? AND login_otp = ? AND enabled = ?))", true, "email", true, true)
	}
	if user.SMSOTPEnabled {
		query = query.Where("(sms_otp_enabled = ? OR EXISTS (SELECT 1 FROM notifications WHERE type = ? AND login_otp = ? AND enabled = ?))", true, "webhook", true, true)
	}
	if user.Disabled || user.Role != model.UserRoleAdmin {
		query = keepEnabledAdmin(query, user.ID)
	}
	return checkUserWrite(query.Select("*").Omit("ID", "CreatedAt").Updates(user))
}

func (r *GormUserRepository) FindByUsername(ctx context.Context, username string) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

func (r *GormUserRepository) FindByID(ctx context.Context, id uint) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).First(&user, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}
