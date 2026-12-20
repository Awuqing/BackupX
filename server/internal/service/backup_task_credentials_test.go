package service

import (
	"errors"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
)

func TestTaskPasswordBoundToDatabaseLogin(t *testing.T) {
	svc, targets, tasks := newBackupTaskServiceForTest(t)
	ctx := t.Context()
	if err := targets.Create(ctx, &model.StorageTarget{Name: "archive", Type: "local_disk", Enabled: true, ConfigCiphertext: "test"}); err != nil {
		t.Fatal(err)
	}
	input := BackupTaskUpsertInput{Name: "db", Type: "mysql", DBHost: "db.invalid", DBPort: 3306, DBUser: "reader", DBName: "app", DBPassword: "test-only", StorageTargetID: 1}
	task, err := svc.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*BackupTaskUpsertInput){
		"host": func(next *BackupTaskUpsertInput) { next.DBHost = "new.invalid" },
		"port": func(next *BackupTaskUpsertInput) { next.DBPort++ },
		"user": func(next *BackupTaskUpsertInput) { next.DBUser = "another" },
		"pool": func(next *BackupTaskUpsertInput) { next.NodePoolTag = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			next := input
			change(&next)
			for _, value := range []string{"", backupTaskMaskedValue} {
				next.DBPassword = value
				_, err := svc.Update(ctx, task.ID, next)
				var apiErr *apperror.AppError
				if !errors.As(err, &apiErr) || apiErr.Code != "BACKUP_TASK_PASSWORD_REQUIRED" {
					t.Fatalf("expected password re-entry, got %v", err)
				}
			}
		})
	}
	stored, err := tasks.FindByID(ctx, task.ID)
	if err != nil || stored == nil || stored.DBHost != input.DBHost || stored.DBPort != input.DBPort || stored.DBUser != input.DBUser || stored.NodePoolTag != "" {
		t.Fatalf("rejected update changed task: %v", err)
	}
	input.DBHost = "new.invalid"
	input.DBPassword = " second-test-only "
	updated, err := svc.Update(ctx, task.ID, input)
	if err != nil || len(updated.MaskedFields) != 1 {
		t.Fatalf("replacement password: %v", err)
	}
	stored, err = tasks.FindByID(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := svc.cipher.Decrypt(stored.DBPasswordCiphertext)
	if err != nil || string(plain) != input.DBPassword {
		t.Fatal("replacement was not saved")
	}
}

func TestDatabaseLoginIncludesNodeInstanceAndTrust(t *testing.T) {
	old := BackupTaskUpsertInput{Type: "sqlserver", DBHost: "localhost", DBPort: 1433, DBUser: "reader", DBName: "app", NodeID: 8}
	next := old
	next.DBName = "ledger"
	next.ExtraConfig = map[string]any{"instanceName": "", "trustServerCertificate": false}
	if !sameDatabaseLogin(old, next) {
		t.Error("default options or database name changed the login")
	}
	for _, options := range []map[string]any{
		{"instanceName": "OTHER"},
		{"trustServerCertificate": true},
		{"TrustServerCertificate": true},
		{"instanceName": 42},
	} {
		next.ExtraConfig = options
		if sameDatabaseLogin(old, next) {
			t.Error("changed SQL Server options accepted")
		}
	}
	next = old
	next.NodeID = 0
	if sameDatabaseLogin(old, next) {
		t.Error("agent to local switch accepted")
	}
	old.Type = "saphana"
	old.ExtraConfig = map[string]any{"instanceNumber": "01"}
	next = old
	next.ExtraConfig = map[string]any{"instanceNumber": "02"}
	if sameDatabaseLogin(old, next) {
		t.Error("changed HANA instance accepted")
	}
	next.ExtraConfig = map[string]any{"instanceNumber": "01", "backupChannels": 3}
	if !sameDatabaseLogin(old, next) {
		t.Error("unrelated HANA options changed the login")
	}
	next.DBName = "OTHER"
	if sameDatabaseLogin(old, next) {
		t.Error("changed HANA tenant inherited direct credentials")
	}
	next = old
	next.ExtraConfig = map[string]any{"instanceNumber": "01", "ViaSystemDB": true}
	if sameDatabaseLogin(old, next) {
		t.Error("system connection inherited tenant credentials")
	}
	old = next
	next.DBName = "OTHER"
	if !sameDatabaseLogin(old, next) {
		t.Error("system connection changed with the target tenant")
	}
}
