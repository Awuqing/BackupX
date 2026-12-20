package database

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileURIKeepsDriveAndSpecialCharactersInPath(t *testing.T) {
	name := filepath.Join(t.TempDir(), "账本 #1 %.db")
	uri, err := FileURI(name)
	if err != nil {
		t.Fatal(err)
	}
	uri.RawQuery = "mode=ro&immutable=1"
	got, err := url.Parse(uri.String())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(uri.String(), "file:///") || got.Host != "" || got.Fragment != "" || got.Query().Get("mode") != "ro" || got.Query().Get("immutable") != "1" {
		t.Fatalf("unexpected URI: %s", uri)
	}
	path := got.Path
	if filepath.VolumeName(name) != "" {
		path = strings.TrimPrefix(path, "/")
	}
	if filepath.FromSlash(path) != name {
		t.Fatalf("path changed: %q != %q", path, name)
	}
}
