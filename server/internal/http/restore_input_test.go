package http

import (
	"strings"
	"testing"
)

func TestDecodeRestoreOptions(t *testing.T) {
	for _, body := range []string{"", "{}", `{"targetPath":"/srv/copy.db"}`, `{"selectedPaths":["a/b"],"targetPath":"/srv/copy"}`, `{"restoreTime":"2026-01-01T00:01:02Z"}`} {
		if _, err := decodeRestoreInput(strings.NewReader(body)); err != nil {
			t.Errorf("%q: %v", body, err)
		}
	}
	for _, body := range []string{
		"null", "[]", "{", "{}{}", `{"target_path":"/srv/safe"}`, `{"targetPath":" "}`, `{"targetPath":null}`,
		`{"targetPath":"/first","targetPath":"/second"}`, `{"restoreTime":""}`, `{"selectedPaths":[]}`,
		`{"selectedPaths":null}`, `{"selectedPaths":[null]}`, `{"selectedPaths":"foo"}`,
	} {
		if _, err := decodeRestoreInput(strings.NewReader(body)); err == nil {
			t.Errorf("unsafe options accepted: %q", body)
		}
	}
}
