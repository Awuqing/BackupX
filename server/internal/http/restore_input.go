package http

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"backupx/server/internal/service"
)

// 兼容无请求体和 {} 的整库恢复。显式提供但无效的选项不能退化为默认位置的全量覆盖。
func decodeRestoreInput(body io.Reader) (service.RestoreOptions, error) {
	var input service.RestoreOptions
	decoder := json.NewDecoder(body)
	start, err := decoder.Token()
	if err == io.EOF {
		return input, nil
	}
	if err != nil {
		return input, err
	}
	if start != json.Delim('{') {
		return input, fmt.Errorf("expected restore options object")
	}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return input, err
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return input, fmt.Errorf("invalid or duplicate restore option")
		}
		seen[key] = true
		switch key {
		case "newDirectoryOnly":
			if err := decoder.Decode(&input.NewDirectoryOnly); err != nil {
				return input, err
			}
			if !input.NewDirectoryOnly {
				return input, fmt.Errorf("newDirectoryOnly requires true")
			}
		case "confirmHanaClearLog":
			if err := decoder.Decode(&input.ConfirmHANAClearLog); err != nil {
				return input, err
			}
			if !input.ConfirmHANAClearLog {
				return input, fmt.Errorf("confirmHanaClearLog requires explicit confirmation")
			}
		case "expectedTaskUpdatedAt":
			if err := decoder.Decode(&input.ExpectedTaskUpdatedAt); err != nil {
				return input, err
			}
			if input.ExpectedTaskUpdatedAt == nil || input.ExpectedTaskUpdatedAt.IsZero() {
				return input, fmt.Errorf("expectedTaskUpdatedAt requires a timestamp")
			}
		case "sourceTargetId":
			if err := decoder.Decode(&input.SourceTargetID); err != nil {
				return input, err
			}
			if input.SourceTargetID == 0 {
				return input, fmt.Errorf("sourceTargetId must be positive")
			}
		case "selectedPaths":
			if err := decoder.Decode(&input.SelectedPaths); err != nil {
				return input, err
			}
			if len(input.SelectedPaths) == 0 {
				return input, fmt.Errorf("selectedPaths cannot be empty")
			}
			for _, path := range input.SelectedPaths {
				if strings.TrimSpace(path) == "" {
					return input, fmt.Errorf("empty selected path")
				}
			}
		case "targetPath", "restoreTime":
			var value string
			if err := decoder.Decode(&value); err != nil {
				return input, err
			}
			value = strings.TrimSpace(value)
			if value == "" {
				return input, fmt.Errorf("empty %s", key)
			}
			if key == "targetPath" {
				input.TargetPath = value
			} else {
				input.RestoreTime = value
			}
		default:
			return input, fmt.Errorf("unknown restore option %q", key)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return input, err
	}
	if input.NewDirectoryOnly && input.TargetPath == "" {
		return input, fmt.Errorf("newDirectoryOnly requires an explicit targetPath")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return input, fmt.Errorf("trailing restore options")
	}
	return input, nil
}
