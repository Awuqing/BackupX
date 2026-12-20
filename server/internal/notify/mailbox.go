package notify

import (
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 仅支持单一裸邮箱。先由 net/mail 校验地址结构，再用允许的邮箱字符构造信封和信头。
// 保留别名、国际化文字和 IP 域字面量，拒绝不可见的方向控制字符与地址列表语法。
func ParseMailbox(value string) (*mail.Address, error) {
	if len(value) > 254 || !utf8.ValidString(value) {
		return nil, errors.New("invalid email address")
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Name != "" || address.Address != value {
		return nil, errors.New("expected a single email address")
	}
	var mailbox strings.Builder
	for _, r := range address.Address {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r) &&
			!strings.ContainsRune("!#$%&'*+-/=?^_`{|}~.@[:]", r) {
			return nil, errors.New("unsupported character in email address")
		}
		mailbox.WriteRune(r)
	}
	return &mail.Address{Address: mailbox.String()}, nil
}
