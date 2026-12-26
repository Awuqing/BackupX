package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveLinkRelativePlacement(t *testing.T) {
	dst := t.TempDir()
	root, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	name := "site/assets/current"
	for _, bad := range []string{"", "/tmp/absolute", "../../../outside"} {
		if err := restoreArchiveLink(root, name, bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, target := range []string{"one", "../version"} {
		if err := restoreArchiveLink(root, name, target); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(filepath.Join(dst, name)); err != nil || got != target {
			t.Fatalf("link = %q, %v", got, err)
		}
	}
	if files, err := os.ReadDir(filepath.Join(dst, "site", "assets")); err != nil || len(files) != 1 {
		t.Fatalf("staging files %v, %v", files, err)
	}
}
