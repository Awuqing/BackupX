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

func TestSAPHANARestoreRequiresOneFullArchiveForTheReviewedTenant(t *testing.T) {
	spec := TaskSpec{TempDir: t.TempDir(), Database: DatabaseSpec{Names: []string{"FIN"}, MaxRetries: 1}}
	const base = "hana_fin_20261218_000000_databackup_"
	for _, names := range [][]string{
		{"hana_foo.log"},
		{"hana_other_20261218_000000_databackup_0_1"},
		{"hana_fin_20261218_000000_logbackup_0_1"},
		{base + "incremental_1234_5678_0_1"},
		{base + "differential_1234_5678_0_1"},
		{base + "0_1", base + "incremental_1234_5678_1_1"},
		{base + "0_1", "hana_fin_20261218_010000_databackup_1_1"},
		{"chan_0/" + base + "0_1", "chan_1/" + base + "1_1"},
	} {
		files := map[string][]byte{}
		for _, name := range names {
			files[name] = []byte("fixture")
		}
		executor := &fakeCommandExecutor{}
		if err := NewSAPHANARunner(executor).Restore(t.Context(), spec, writeTestTar(t, files), NopLogWriter{}); err == nil || executor.lastName != "" {
			t.Fatalf("unsafe restore reached the client: %v %v", names, err)
		}
	}
	executor := &fakeCommandExecutor{}
	archive := writeTestTar(t, map[string][]byte{base + "0_1": []byte("fixture"), base + "1_1": []byte("fixture")})
	if err := NewSAPHANARunner(executor).Restore(t.Context(), spec, archive, NopLogWriter{}); err != nil || executor.lastName != "hdbsql" {
		t.Fatalf("complete archive: %v", err)
	}
}
