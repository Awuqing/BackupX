package security

import (
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const PasswordCost = 12
const MaxLoginPasswordBytes = 72

// 仅用于设置新登录密码。其他调用方还会用 HashPassword 处理一次性验证码。
func ValidateNewPassword(password string) error {
	if !utf8.ValidString(password) || strings.TrimSpace(password) == "" || utf8.RuneCountInString(password) < 8 {
		return errors.New("密码至少需要 8 个字符，不能全为空白")
	}
	if len(password) > MaxLoginPasswordBytes {
		return errors.New("密码的 UTF-8 长度不能超过 72 字节")
	}
	return nil
}

func HashPassword(password string) (string, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), PasswordCost)
	if err != nil {
		return "", err
	}
	return string(hashed), nil
}

func ComparePassword(hashedPassword, plainPassword string) error {
	return bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(plainPassword))
}
