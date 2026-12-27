package http

import (
	"encoding/json"
	"io"
)

// decodeStringObject 只接受一个字符串值对象，拒绝 null、重复键和尾随内容。
func decodeStringObject(body io.Reader) (map[string]string, bool) {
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
