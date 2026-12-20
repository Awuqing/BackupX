package service

import (
	"strings"
	"unicode/utf8"

	"backupx/server/internal/apperror"
	"backupx/server/internal/security"
)

// HTTP 字段长度检查发生在去除首尾空白前。登录时还需满足最短用户名长度。
func validateAccountInput(username, displayName, password string, requirePassword bool) error {
	if n := utf8.RuneCountInString(strings.TrimSpace(username)); n < 3 || n > 64 {
		return apperror.BadRequest("USER_INVALID", "用户名需为 3 至 64 个字符", nil)
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(displayName)); n == 0 || n > 128 {
		return apperror.BadRequest("USER_INVALID", "显示名称需为 1 至 128 个字符", nil)
	}
	if requirePassword || password != "" {
		return validateAccountPassword(password)
	}
	return nil
}

func validateAccountPassword(password string) error {
	if err := security.ValidateNewPassword(password); err != nil {
		return apperror.BadRequest("AUTH_PASSWORD_INVALID", err.Error(), nil)
	}
	return nil
}
