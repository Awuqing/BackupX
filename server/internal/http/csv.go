package http

import (
	"strings"
	"unicode"
)

// 用户输入的名称、日志等字段只能作为文本传给电子表格。
func csvText(value string) string {
	first := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\ufeff'
	})
	if first != "" && strings.ContainsAny(first[:1], "=+-@") {
		return "'" + value
	}
	return value
}
