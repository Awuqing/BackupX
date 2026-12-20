package rclone

import "testing"

func TestPreparePasswordsRespectsPasswordMetadata(t *testing.T) {
	for _, tc := range []struct{ kind, field string }{
		{"webdav", "password"}, {"ftp", "password"}, {"sftp", "pass"}, {"rclone", "pass"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			previous := map[string]any{"backend": "sftp", tc.field: "existing"}
			for _, value := range []any{"", nil, "********", " new password "} {
				next := map[string]any{tc.field: value, "key_pem": "pem", "host": "example.invalid"}
				if err := PreparePasswords(tc.kind, next, previous); err != nil {
					t.Fatal(err)
				}
				if next["key_pem"] != "pem" || next["host"] != "example.invalid" || previous[tc.field] != "existing" {
					t.Fatal("unrelated credentials changed")
				}
				if (value == " new password ") == (next[tc.field] == value) {
					t.Fatal("unexpected transformation of a new or masked option")
				}
			}
			if err := PreparePasswords(tc.kind, map[string]any{tc.field: 123}, previous); err == nil {
				t.Fatal("accepted non-string password")
			}
		})
	}
	s3 := map[string]any{"secretAccessKey": "value"}
	if err := PreparePasswords("s3", s3, nil); err != nil || s3["secretAccessKey"] != "value" {
		t.Fatal("ordinary S3 secret was reformatted")
	}
}
