package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackintCLIWithLocalCatalog(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	storage := filepath.Join(dir, "local storage")
	if err := os.Mkdir(storage, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]string{"basePath": storage})
	if err != nil {
		t.Fatal(err)
	}
	params := strings.Join([]string{
		"#STORAGE_TYPE = local_disk",
		"STORAGE_CONFIG_JSON = \"local config.json\"",
		"CATALOG_DB = catalog.db",
		"LOG_FILE = backint.log",
		"COMPRESS = true",
		"KEY_PREFIX = /hana/",
	}, "\n")
	payload := strings.Repeat("data\x00", 512)
	for file, body := range map[string]string{"local config.json": string(raw), "backint.params": params, "data part": payload} {
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}

	// 分别从参数文件重新打开本地目录，只有 EBID 在几次调用之间传递。
	call := func(function, request string) string {
		t.Helper()
		if err := os.WriteFile("requests", []byte(request+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		stderr := os.Stderr
		runBackint([]string{
			"-f", function, "-p", "backint.params", "-i", "requests", "-o", "responses",
			"-u", "test", "-c", "test", "-l", "unused", "-v", "1",
		})
		if os.Stderr != stderr {
			t.Fatal("stderr was not restored")
		}
		result, err := os.ReadFile("responses")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(result))
	}
	saved := call("backup", "\"data part\"")
	fields := strings.Fields(saved)
	if len(fields) < 2 || saved != "#SAVED "+fields[1]+" \"data part\"" {
		t.Fatalf("backup: %q", saved)
	}
	id := fields[1]
	object := filepath.Join(storage, "hana", id+".bin.gz")
	if info, err := os.Stat(object); err != nil || info.Size() == 0 || info.Size() >= int64(len(payload)) {
		t.Fatalf("compressed object: %v, %v", info, err)
	}
	if result := call("inquire", "#NULL"); result != fmt.Sprintf("#BACKUP %q", id) {
		t.Fatalf("inquire: %q", result)
	}
	if result := call("restore", id+" \"restored part\""); result != fmt.Sprintf("#RESTORED %q \"restored part\"", id) {
		t.Fatalf("restore: %q", result)
	}
	if data, err := os.ReadFile("restored part"); err != nil || string(data) != payload {
		t.Fatalf("restored %d bytes, error %v", len(data), err)
	}
	if result := call("delete", "#EBID "+id); result != fmt.Sprintf("#DELETED %q", id) {
		t.Fatalf("delete: %q", result)
	}
	if _, err := os.Stat(object); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted object: %v", err)
	}
	if result := call("inquire", "#EBID "+id); result != fmt.Sprintf("#NOTFOUND %q", id) {
		t.Fatalf("inquire after delete: %q", result)
	}
}

func TestBackintLogRedirection(t *testing.T) {
	orig := os.Stderr
	dir := t.TempDir()
	if _, err := redirectStderr(dir); err == nil || os.Stderr != orig {
		t.Fatal("invalid log destination changed stderr")
	}
	restore, err := redirectStderr("")
	if err != nil {
		t.Fatal(err)
	}
	restore()
	if os.Stderr != orig {
		t.Fatal("empty log destination changed stderr")
	}
	path := filepath.Join(dir, "backint.log")
	for _, line := range []string{"first", "second"} {
		restore, err := redirectStderr(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = fmt.Fprintln(os.Stderr, line)
		restore()
		if err != nil || os.Stderr != orig {
			t.Fatalf("redirected output: %v", err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "first\nsecond\n" {
		t.Fatalf("expected both logged lines, got %q: %v", got, err)
	}
}
