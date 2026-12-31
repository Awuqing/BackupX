package rclone

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"backupx/server/internal/storage"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
)

// Keep rclone's option parser, replacing only the final backend constructor.
// This test must run serially since rclone's backend registry is global.
func TestStorageFactoriesPassNativeOptions(t *testing.T) {
	saved := fs.Registry
	t.Cleanup(func() { fs.Registry = saved })
	stop := errors.New("captured backend settings")
	drive := map[string]any{"clientId": " client ", "clientSecret": " value ", "refreshToken": "sample-token", "folderId": "folder"}
	cases := []struct {
		name          string
		factory       storage.ProviderFactory
		cfg           map[string]any
		backend, root string
		options       map[string]string
	}{
		{"drive", NewGoogleDriveFactory(), drive, "drive", "", map[string]string{"client_id": "client", "root_folder_id": "folder"}},
		{"ftp", NewFTPFactory(), map[string]any{"host": "files.invalid", "basePath": "reports", "useTLS": true}, "ftp", "reports", map[string]string{"host": "files.invalid", "user": "anonymous", "port": "21", "explicit_tls": "true"}},
		{"webdav", NewWebDAVFactory(), map[string]any{"endpoint": "https://files.invalid/", "basePath": "reports"}, "webdav", "reports", map[string]string{"url": "https://files.invalid"}},
		{"aliyun", NewAliyunOSSFactory(), map[string]any{"region": "cn-test", "bucket": "archives"}, "s3", "archives", map[string]string{"provider": "Alibaba", "endpoint": "https://oss-cn-test.aliyuncs.com"}},
		{"aliyun internal", NewAliyunOSSFactory(), map[string]any{"region": "cn-test", "bucket": "archives", "internalNetwork": true}, "s3", "archives", map[string]string{"endpoint": "https://oss-cn-test-internal.aliyuncs.com"}},
		{"tencent", NewTencentCOSFactory(), map[string]any{"region": "ap-test", "bucket": "archives"}, "s3", "archives", map[string]string{"provider": "TencentCOS", "endpoint": "https://cos.ap-test.myqcloud.com"}},
		{"qiniu", NewQiniuKodoFactory(), map[string]any{"region": "z0", "bucket": "archives"}, "s3", "archives", map[string]string{"provider": "Qiniu", "endpoint": "https://s3-cn-east-1.qiniucs.com", "force_path_style": "true"}},
		{"native", NewBackendFactory("sftp"), map[string]any{"host": "files.invalid", "root": " reports ", "port": 2222, "user": "  "}, "sftp", "reports", map[string]string{"host": "files.invalid", "port": "2222"}},
		{"generic", NewRcloneFactory(), map[string]any{"backend": "sftp", "host": "files.invalid", "root": "reports", "user": "  "}, "sftp", "reports", map[string]string{"host": "files.invalid"}},
		{"s3", NewS3Factory(), map[string]any{"bucket": "archives", "accessKeyId": "example", "secretAccessKey": "sample", "forcePathStyle": true}, "s3", "archives", map[string]string{"force_path_style": "true", "env_auth": "false"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs.Registry = saved
			reg, err := fs.Find(tc.backend)
			if err != nil {
				t.Fatal(err)
			}
			stub := *reg
			stub.NewFs = func(_ context.Context, _ string, root string, config configmap.Mapper) (fs.Fs, error) {
				if root != tc.root {
					t.Errorf("root %q, want %q", root, tc.root)
				}
				for name, want := range tc.options {
					if got, ok := config.Get(name); !ok || got != want {
						t.Errorf("%s = %q, want %q", name, got, want)
					}
				}
				if tc.backend == "drive" {
					token, _ := config.Get("token")
					var data map[string]string
					if err := json.Unmarshal([]byte(token), &data); err != nil || data["refresh_token"] != "sample-token" {
						t.Errorf("incorrect refresh configuration: %v", err)
					}
				}
				return nil, stop
			}
			fs.Registry = []*fs.RegInfo{&stub}
			if _, err := tc.factory.New(t.Context(), tc.cfg); !errors.Is(err, stop) {
				t.Fatalf("expected parsed options at constructor, got %v", err)
			}
		})
	}
}

func TestStorageFactoriesRejectIncompleteConfig(t *testing.T) {
	ctx := t.Context()
	for _, factory := range []storage.ProviderFactory{NewLocalDiskFactory(), NewS3Factory(), NewWebDAVFactory(), NewGoogleDriveFactory(), NewFTPFactory(), NewAliyunOSSFactory(), NewTencentCOSFactory(), NewQiniuKodoFactory()} {
		t.Run(factory.Type(), func(t *testing.T) {
			for _, cfg := range []map[string]any{nil, {"notJson": make(chan string)}} {
				if _, err := factory.New(ctx, cfg); err == nil {
					t.Fatalf("accepted invalid config %v", cfg)
				}
			}
		})
	}
	if _, err := NewQiniuKodoFactory().New(ctx, map[string]any{"region": "unlisted-region"}); err == nil {
		t.Error("accepted unknown qiniu region")
	}
	if _, err := NewGoogleDriveFactory().New(ctx, map[string]any{"clientId": "sample", "clientSecret": "value"}); err == nil {
		t.Error("accepted missing drive refresh token")
	}
	for _, factory := range []storage.ProviderFactory{NewTencentCOSFactory(), NewQiniuKodoFactory(), NewAliyunOSSFactory()} {
		if !slices.Contains(factory.SensitiveFields(), "secretAccessKey") {
			t.Errorf("%s metadata missing secret field", factory.Type())
		}
	}
}

func TestTransferOptionsAreScopedToContext(t *testing.T) {
	ctx := t.Context()
	initial := fs.GetConfig(ctx).LowLevelRetries
	limited := ConfiguredContext(ctx, TransferConfig{LowLevelRetries: initial + 1, BandwidthLimit: "1M"})
	if fs.GetConfig(limited).LowLevelRetries != initial+1 || len(fs.GetConfig(limited).BwLimit) == 0 || fs.GetConfig(ctx).LowLevelRetries != initial {
		t.Fatal("transfer settings did not stay local to the derived context")
	}
}
