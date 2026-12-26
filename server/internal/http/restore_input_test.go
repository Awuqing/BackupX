package http

import (
	"strings"
	"testing"
)

func TestDecodeRestoreOptions(t *testing.T) {
	hana, err := decodeRestoreInput(strings.NewReader(`{"confirmHanaClearLog":true}`))
	if err != nil || !hana.ConfirmHANAClearLog {
		t.Fatalf("missing confirmation: %v", err)
	}
	withRevision, err := decodeRestoreInput(strings.NewReader(`{"expectedTaskUpdatedAt":"2026-12-18T02:30:00.123456789+08:00"}`))
	if err != nil || withRevision.ExpectedTaskUpdatedAt == nil || withRevision.ExpectedTaskUpdatedAt.Nanosecond() != 123456789 {
		t.Fatalf("lost revision: %+v %v", withRevision, err)
	}
	copy, err := decodeRestoreInput(strings.NewReader(`{"sourceTargetId":9,"targetPath":"/srv/restore","selectedPaths":["a/b"]}`))
	if err != nil || copy.SourceTargetID != 9 || copy.TargetPath != "/srv/restore" || len(copy.SelectedPaths) != 1 {
		t.Fatalf("selected source: %+v %v", copy, err)
	}
	for _, body := range []string{"", "{}", `{"newDirectoryOnly":true,"targetPath":"/srv/new"}`, `{"targetPath":"/srv/copy.db"}`, `{"selectedPaths":["a/b"],"targetPath":"/srv/copy"}`, `{"restoreTime":"2026-01-01T00:01:02Z"}`} {
		if _, err := decodeRestoreInput(strings.NewReader(body)); err != nil {
			t.Errorf("%q: %v", body, err)
		}
	}
	for _, body := range []string{
		`{"newDirectoryOnly":null}`, `{"newDirectoryOnly":false}`, `{"newDirectoryOnly":true}`, `{"newDirectoryOnly":"false","targetPath":"/srv/new"}`,
		`{"confirmHanaClearLog":false}`, `{"confirmHanaClearLog":"true"}`, `{"confirmHanaClearLog":null}`,
		`{"expectedTaskUpdatedAt":null}`, `{"expectedTaskUpdatedAt":""}`, `{"expectedTaskUpdatedAt":"2026-01-01"}`,
		`{"expectedTaskUpdatedAt":"0001-01-01T00:00:00Z"}`, `{"expectedTaskUpdatedAt":1234}`,
		"null", "[]", "{", "{}{}", `{"target_path":"/srv/safe"}`, `{"targetPath":" "}`, `{"targetPath":null}`,
		`{"targetPath":"/first","targetPath":"/second"}`, `{"restoreTime":""}`, `{"selectedPaths":[]}`,
		`{"selectedPaths":null}`, `{"selectedPaths":[null]}`, `{"selectedPaths":"foo"}`,
		`{"sourceTargetId":0}`, `{"sourceTargetId":null}`, `{"sourceTargetId":-1}`, `{"sourceTargetId":"9"}`,
		`{"sourceTargetId":1.5}`, `{"sourceTargetId":9,"sourceTargetId":2}`, `{"sourceTargetId":9,"storagePath":"object"}`,
	} {
		if _, err := decodeRestoreInput(strings.NewReader(body)); err == nil {
			t.Errorf("unsafe options accepted: %q", body)
		}
	}
}
