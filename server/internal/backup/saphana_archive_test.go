package backup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSAPHANAOwnsOnlyItsTemporaryDirectories(t *testing.T) {
	spec := TaskSpec{TempDir: t.TempDir(), Database: DatabaseSpec{MaxRetries: 1}}
	keep := filepath.Join(spec.TempDir, "unrelated")
	if err := os.WriteFile(keep, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, wantErr := range []error{errors.New("fail"), nil} {
		executor := &fakeCommandExecutor{runFunc: func(string, []string, CommandOptions) error { return wantErr }}
		runner := NewSAPHANARunner(executor)
		if result, err := runner.Run(t.Context(), spec, NopLogWriter{}); err == nil || result != nil {
			t.Fatal("no HANA data was produced")
		}
		if err := runner.Restore(t.Context(), spec, keep, NopLogWriter{}); err == nil {
			t.Fatal("accepted an invalid archive")
		}
		entries, err := os.ReadDir(spec.TempDir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "unrelated" {
			t.Fatalf("temp files %v (%v)", entries, err)
		}
	}
}
