package backup

import (
	"strings"
	"testing"
)

func TestSAPHANATenantAndBackupPaths(t *testing.T) {
	for _, name := range []string{"sales team", "srv/db", "sales.2025", "O'Brien"} {
		if err := ValidateDatabaseScope("saphana", name); err == nil {
			t.Errorf("not a plain tenant identifier: %s", name)
		}
	}
	if err := ValidateDatabaseScope("saphana", "DATA_02"); err != nil {
		t.Fatal(err)
	}
	if got := buildBackupSQL("DATA_02", "/srv/O'Brien/prefix", "data", "full"); got != "BACKUP DATA FOR DATA_02 USING FILE ('/srv/O''Brien/prefix')" {
		t.Error(got)
	}
}

func TestSAPHANAOptionsRemoteMatchLocal(t *testing.T) {
	local, err := ValidateSAPHANAOptions(DatabaseSpec{InstanceNumber: "03", BackupType: "data", BackupLevel: "differential", BackupChannels: 1, MaxRetries: 1})
	if err != nil {
		t.Fatal(err)
	}
	remote, err := ValidateSAPHANAOptions(DatabaseSpec{ExtraConfig: `{"instanceNumber":" 03 ","backupLevel":"Differential","backupType":"DATA","backupChannels":1,"maxRetries":1,"other":true}`})
	if err != nil || remote != local || remote.MaxAttempts != 1 || remote.BackupChannels != 1 {
		t.Fatalf("different options: %+v %v", remote, err)
	}
	defaults, err := ValidateSAPHANAOptions(DatabaseSpec{})
	if err != nil || defaults.MaxAttempts != 3 || defaults.BackupChannels != 1 || defaults.BackupLevel != "full" || defaults.BackupType != "data" {
		t.Fatalf("defaults: %+v %v", defaults, err)
	}
}

func TestSAPHANAOptionsInvalidNeverReachClient(t *testing.T) {
	executor := &fakeCommandExecutor{}
	runner := NewSAPHANARunner(executor)
	for _, extra := range []string{`{"backupChannels":0}`, `{"backupChannels":2}`, `{"backupChannels":33}`, `{"maxRetries":11}`, `{"maxRetries":1.5}`, `{"backupLevel":"other"}`, `{"backupType":"other"}`, `{"maxRetries":`} {
		task := TaskSpec{Type: "saphana", Database: DatabaseSpec{Names: []string{"DEMO"}, ExtraConfig: extra}, TempDir: t.TempDir()}
		if _, err := runner.Run(t.Context(), task, NopLogWriter{}); err == nil || !strings.Contains(err.Error(), "SAP HANA") {
			t.Fatalf("backup %s: %v", extra, err)
		}
		if err := runner.Restore(t.Context(), task, "unused", NopLogWriter{}); err == nil || !strings.Contains(err.Error(), "SAP HANA") {
			t.Fatalf("restore %s: %v", extra, err)
		}
	}
	if executor.lastName != "" {
		t.Fatal("invalid config executed")
	}
}
