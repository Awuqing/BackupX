package compress

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestGzipOptionalFilename(t *testing.T) {
	for _, tc := range []struct{ name, header string }{
		{"site.tar", "site.tar"},
		{"café.tar", "café.tar"},
		{"备份演练 · 站点文件.tar", ""},
		{"資料📦.tar", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), tc.name)
			if err := os.WriteFile(source, []byte("归档内容"), 0600); err != nil {
				t.Fatal(err)
			}
			target, err := GzipFile(source)
			if err != nil || target != source+".gz" {
				t.Fatalf("compress: %q %v", target, err)
			}
			file, err := os.Open(target)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			reader, err := gzip.NewReader(file)
			if err != nil {
				t.Fatal(err)
			}
			if reader.Name != tc.header {
				t.Fatalf("header: got %q want %q", reader.Name, tc.header)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(source); err != nil {
				t.Fatal(err)
			}
			got, err := GunzipFile(target)
			if err != nil || got != source {
				t.Fatalf("decompress: %q %v", got, err)
			}
			if data, err := os.ReadFile(got); err != nil || string(data) != "归档内容" {
				t.Fatalf("payload: %q %v", data, err)
			}
		})
	}
}

func TestGzipAndGunzipFile(t *testing.T) {
	sourcePath := filepath.Join(t.TempDir(), "payload.txt")
	if err := os.WriteFile(sourcePath, []byte("payload"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	compressedPath, err := GzipFile(sourcePath)
	if err != nil {
		t.Fatalf("GzipFile returned error: %v", err)
	}
	decompressedPath, err := GunzipFile(compressedPath)
	if err != nil {
		t.Fatalf("GunzipFile returned error: %v", err)
	}
	content, err := os.ReadFile(decompressedPath)
	if err != nil {
		t.Fatalf("ReadFile returned error: %v", err)
	}
	if string(content) != "payload" {
		t.Fatalf("unexpected decompressed content: %s", string(content))
	}
}
