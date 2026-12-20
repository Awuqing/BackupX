package http

import (
	"encoding/json"
	"io"
)

// 空字符串可清除配置。不能把 null、重复键或包含第二个对象的请求解释为清空。
func decodeSettings(body io.Reader) (map[string]string, bool) {
	decoder := json.NewDecoder(body)
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return nil, false
	}
	fields := make(map[string]string)
	for decoder.More() {
		token, err := decoder.Token()
		key, valid := token.(string)
		if err != nil || !valid {
			return nil, false
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, false
		}
		token, err = decoder.Token()
		value, valid := token.(string)
		if err != nil || !valid {
			return nil, false
		}
		fields[key] = value
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim('}') {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	return fields, true
}
