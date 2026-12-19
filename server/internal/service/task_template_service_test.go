package service

import (
	"encoding/json"
	"path/filepath"
	"slices"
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

func TestTaskTemplateApplyOverride(t *testing.T) {
	ctx := t.Context()
	s := templateHarness(t)
	tpl, err := s.Create(ctx, "admin", TaskTemplateUpsertInput{Name: "sites", Payload: BackupTaskUpsertInput{
		Type: "file", Name: "site", SourcePath: "/a", SourcePaths: []string{"/a", "/b"}, NodePoolTag: "sites", StorageTargetID: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	local := uint(0)
	rows := []TaskTemplateVariables{
		{Name: "single", SourcePath: " /c ", NodeID: &local},
		{Name: "multiple", SourcePath: "/ignored", SourcePaths: []string{"/d", " /e "}},
		{Name: "empty", SourcePaths: []string{" "}},
		{Name: "inherited"},
	}
	results, err := s.Apply(ctx, tpl.ID, TaskTemplateApplyInput{Variables: rows})
	if err != nil || len(results) != len(rows) {
		t.Fatalf("apply: %v %+v", err, results)
	}
	for i, paths := range [][]string{{"/c"}, {"/d", "/e"}, nil, {"/a", "/b"}} {
		r := results[i]
		if r.Name != rows[i].Name || r.Success != (paths != nil) {
			t.Fatalf("row %d: %+v", i, r)
		}
		if paths == nil {
			continue
		}
		task, err := s.tasks.Get(ctx, r.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.Enabled || task.SourcePath != paths[0] || !slices.Equal(task.SourcePaths, paths) || (i == 0) != (task.NodePoolTag == "") {
			t.Fatalf("row %d: paths=%v pool=%q enabled=%v", i, task.SourcePaths, task.NodePoolTag, task.Enabled)
		}
	}
	sqlite := mergeVariables(BackupTaskUpsertInput{DBPath: "/default.db"}, TaskTemplateVariables{DBPath: " /other.db "})
	if sqlite.DBPath != "/other.db" {
		t.Fatal(sqlite.DBPath)
	}
}

func TestTaskTemplateApplyPartialErrors(t *testing.T) {
	s := templateHarness(t)
	ctx := t.Context()
	tpl, err := s.Create(ctx, "operator", TaskTemplateUpsertInput{Name: "database", Payload: BackupTaskUpsertInput{Type: "sqlite", Name: "example", StorageTargetID: 1, DBPath: "/a.db"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{0, 101} {
		if _, err := s.Apply(ctx, tpl.ID, TaskTemplateApplyInput{Variables: make([]TaskTemplateVariables, size)}); err == nil {
			t.Fatalf("accepted %d rows", size)
		}
	}
	names := []TaskTemplateVariables{
		{Name: "   "}, {Name: strings.Repeat("甲", 101)}, {Name: " 甲 ", DBPath: "/other.db"},
		{Name: "甲"}, {Name: "乙", Tags: strings.Repeat("t", 501)}, {Name: "丙"},
	}
	results, err := s.Apply(ctx, tpl.ID, TaskTemplateApplyInput{Variables: names})
	if err != nil || len(results) != len(names) {
		t.Fatalf("apply: %+v %v", results, err)
	}
	for i, r := range results {
		ok := i == 2 || i == 5
		if r.Name != strings.TrimSpace(names[i].Name) || r.Success != ok || (r.TaskID > 0) != ok || (r.Error == "") != ok {
			t.Fatalf("row %d: %+v", i, r)
		}
	}
	task, err := s.tasks.Get(ctx, results[2].TaskID)
	if err != nil || task.DBPath != "/other.db" {
		t.Fatalf("SQLite path: %v %v", task, err)
	}
}

func TestTaskTemplateRejectStaleEditAndApply(t *testing.T) {
	ctx := t.Context()
	s := templateHarness(t)
	input := TaskTemplateUpsertInput{Name: "original", Description: "initial", Payload: BackupTaskUpsertInput{Type: "file", Name: "site", StorageTargetID: 1, SourcePath: "/a"}}
	tpl, err := s.Create(ctx, "operator", input)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.templates.List(ctx)
	if err != nil || len(list) != 1 || list[0].Payload != "" {
		t.Fatal("list must only load metadata")
	}
	stale, err := s.templates.FindByID(ctx, tpl.ID)
	if err != nil {
		t.Fatal(err)
	}
	input.ExpectedUpdatedAt = tpl.UpdatedAt
	input.Description = ""
	input.Payload.SourcePath = "/b"
	newer, err := s.Update(ctx, tpl.ID, input)
	if err != nil || newer.Description != "" || newer.CreatedBy != "operator" {
		t.Fatalf("update: %+v %v", newer, err)
	}
	if _, err := s.Update(ctx, tpl.ID, input); err == nil {
		t.Fatal("accepted stale edit")
	}
	if err := s.templates.Update(ctx, stale); err == nil {
		t.Fatal("overwrote concurrent edit")
	}
	if _, err := s.Apply(ctx, tpl.ID, TaskTemplateApplyInput{ExpectedUpdatedAt: tpl.UpdatedAt, Variables: []TaskTemplateVariables{{Name: "old"}}}); err == nil {
		t.Fatal("applied unseen parameters")
	}
	if err := s.Delete(ctx, tpl.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.templates.Update(ctx, stale); err == nil {
		t.Fatal("revived deleted template")
	}
}

func TestTemplatePasswordBoundToDatabaseLogin(t *testing.T) {
	ctx := t.Context()
	s := templateHarness(t)
	in := TaskTemplateUpsertInput{Name: "db", Payload: BackupTaskUpsertInput{
		Type: "mysql", Name: "db", DBHost: "db.invalid", DBUser: "reader", DBPort: 3306,
		DBName: "orders", DBPassword: "template-only", StorageTargetID: 1,
	}}
	created, err := s.Create(ctx, "admin", in)
	if err != nil {
		t.Fatal(err)
	}
	change := TaskTemplateUpsertInput{Name: in.Name, Payload: created.Payload}
	change.Payload.DBHost = "new.invalid"
	if _, err := s.Update(ctx, created.ID, change); err == nil {
		t.Fatal("moved template must require a new password")
	}
	change.Payload = created.Payload
	change.Payload.NodeID = 3
	change.Payload.DBPassword = backupTaskMaskedValue
	if _, err := s.Update(ctx, created.ID, change); err == nil {
		t.Fatal("mask must not transfer credentials to a new execution node")
	}
	stored, err := s.loadTemplate(ctx, created.ID)
	if err != nil || stored.Payload.DBHost != in.Payload.DBHost || stored.Payload.NodeID != 0 || stored.Payload.DBPassword != in.Payload.DBPassword {
		t.Fatal("rejected update changed template")
	}
	change.Payload.DBPassword = "new-password"
	updated, err := s.Update(ctx, created.ID, change)
	if err != nil || updated.Payload.NodeID != 3 || updated.Payload.DBPassword != "" {
		t.Fatalf("replacement: %v", err)
	}
}

func TestApplyDatabaseTemplateIsolatesEachLogin(t *testing.T) {
	ctx := t.Context()
	s := templateHarness(t)
	template, err := s.Create(ctx, "admin", TaskTemplateUpsertInput{Name: "db", Payload: BackupTaskUpsertInput{
		Type: "mysql", Name: "db", DBHost: "db.invalid", DBPort: 3306, DBUser: "reader", DBName: "app",
		DBPassword: "base-test-value", NodePoolTag: "source", StorageTargetID: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	local, agent := uint(0), uint(9)
	variables := []TaskTemplateVariables{
		{Name: "new-host", DBHost: "another.invalid"},
		{Name: "agent", NodeID: &agent, DBPassword: backupTaskMaskedValue},
		{Name: "local", NodeID: &local},
		{Name: "replacement", DBHost: "other.invalid", NodeID: &local, DBPassword: " row-test-value "},
		{Name: "oversized", DBPassword: strings.Repeat("字", 256)},
		{Name: "same", DBHost: " db.invalid ", DBName: "other"},
	}
	items, err := s.Apply(ctx, template.ID, TaskTemplateApplyInput{Variables: variables})
	if err != nil || len(items) != len(variables) {
		t.Fatalf("apply: %v", err)
	}
	for i, item := range items {
		if i != 3 && i != 5 {
			if item.Success || item.TaskID != 0 || !strings.Contains(item.Error, "密码") {
				t.Errorf("row %d should require a valid password", i)
			}
			continue
		}
		if !item.Success {
			t.Fatalf("row %d: %s", i, item.Error)
		}
		task, err := s.tasks.tasks.FindByID(ctx, item.TaskID)
		if err != nil || task == nil {
			t.Fatalf("row %d: %v", i, err)
		}
		want := "base-test-value"
		if i == 3 {
			want = variables[i].DBPassword
		}
		raw, err := s.tasks.cipher.Decrypt(task.DBPasswordCiphertext)
		if err != nil || string(raw) != want {
			t.Errorf("unexpected credential on row %d", i)
		}
	}
	encoded, err := json.Marshal(items)
	if err != nil || strings.Contains(string(encoded), "test-value") {
		t.Fatal("credentials in row results")
	}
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
