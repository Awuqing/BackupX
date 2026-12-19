package service

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/database"
	"backupx/server/internal/logger"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
	"backupx/server/internal/storage/codec"
)

func templateHarness(t *testing.T) *TaskTemplateService {
	t.Helper()
	log, err := logger.New(config.LogConfig{Level: "error"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "templates.db")}, log)
	if err != nil {
		t.Fatal(err)
	}
	closeTestDatabase(t, db)
	targets := repository.NewStorageTargetRepository(db)
	if err := targets.Create(t.Context(), &model.StorageTarget{Name: "local", Type: "local_disk", Enabled: true, ConfigCiphertext: "fixture"}); err != nil {
		t.Fatal(err)
	}
	tasks := NewBackupTaskService(repository.NewBackupTaskRepository(db), targets, codec.NewConfigCipher("template-fixture"))
	return NewTaskTemplateService(repository.NewTaskTemplateRepository(db), tasks)
}

func TestTaskTemplateCredentials(t *testing.T) {
	ctx := t.Context()
	s := templateHarness(t)
	input := TaskTemplateUpsertInput{Name: "mysql", Payload: BackupTaskUpsertInput{
		Type: "mysql", Name: "sample", Enabled: true, DBHost: "db.example.invalid", DBPort: 3306,
		DBUser: "example", DBName: "orders", DBPassword: "template-private-marker", StorageTargetID: 1,
		RetentionDays: 7, MaxBackups: 5, Compression: "gzip",
	}}
	created, err := s.Create(ctx, "admin", input)
	if err != nil {
		t.Fatal(err)
	}
	if len(created.MaskedFields) != 1 || created.Payload.DBPassword != "" {
		t.Fatal("unexpected credential in create response")
	}
	row, err := s.templates.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.Payload, input.Payload.DBPassword) || !strings.HasPrefix(row.Payload, encryptedTemplatePrefix) {
		t.Fatal("expected protected payload")
	}
	legacy, err := json.Marshal(input.Payload)
	if err != nil {
		t.Fatal(err)
	}
	row.Payload = string(legacy)
	if err := s.templates.Update(ctx, row); err != nil {
		t.Fatal(err)
	}
	detail, err := s.Get(ctx, row.ID)
	if err != nil || detail.Payload.DBPassword != "" {
		t.Fatal("legacy read failed to protect password")
	}
	updated, err := s.Update(ctx, row.ID, TaskTemplateUpsertInput{Name: "renamed", Payload: detail.Payload})
	if err != nil || updated.Payload.DBPassword != "" {
		t.Fatalf("update: %v", err)
	}
	stored, err := s.templates.FindByID(ctx, row.ID)
	if err != nil || strings.Contains(stored.Payload, input.Payload.DBPassword) {
		t.Fatal("legacy save must protect payload")
	}
	results, err := s.Apply(ctx, row.ID, TaskTemplateApplyInput{Variables: []TaskTemplateVariables{{Name: "generated"}}})
	if err != nil || len(results) != 1 || !results[0].Success {
		t.Fatalf("apply: %+v %v", results, err)
	}
	generated, err := s.tasks.tasks.FindByID(ctx, results[0].TaskID)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.tasks.cipher.Decrypt(generated.DBPasswordCiphertext)
	if err != nil || string(plain) != input.Payload.DBPassword {
		t.Fatal("credential lost when applying updated template")
	}
}
