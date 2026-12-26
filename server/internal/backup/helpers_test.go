package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateTempArtifactInitializesConfiguredRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "new", "backup")
	dir, path, err := createTempArtifact(root, "demo", "tar")
	if err != nil || filepath.Dir(dir) != root || filepath.Dir(path) != dir {
		t.Fatalf("wrong working directory %q, %q: %v", dir, path, err)
	}
	if err := os.WriteFile(path, []byte("backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := createTempArtifact(path, "demo", "tar"); err == nil {
		t.Fatal("silently switched directories when the configured path was occupied")
	}
}
