package service

import (
	"errors"
	"testing"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func TestDeleteNodeProtectsOriginalExecutionAfterTaskMigration(t *testing.T) {
	db := newServiceTestDatabase(t)
	ctx := t.Context()
	repo := repository.NewNodeRepository(db)
	svc := NewNodeService(repo, "test")
	node := &model.Node{Name: "east", Token: "node-credential"}
	if err := repo.Create(ctx, node); err != nil {
		t.Fatal(err)
	}
	expect := func(name, code string) {
		t.Helper()
		err := svc.Delete(ctx, node.ID, name)
		var failure *apperror.AppError
		if !errors.As(err, &failure) || failure.Code != code {
			t.Fatalf("expected %s: %v", code, err)
		}
	}
	expect("west", "NODE_CHANGED")
	task := &model.BackupTask{NodeID: node.ID, Name: "archive"}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	expect("", "NODE_HAS_TASKS")
	if err := db.Model(task).Update("node_id", 0).Error; err != nil {
		t.Fatal(err)
	}
	record := &model.BackupRecord{TaskID: task.ID, NodeID: node.ID, Status: model.BackupRecordStatusRunning}
	if err := db.Create(record).Error; err != nil {
		t.Fatal(err)
	}
	expect(node.Name, "NODE_BUSY")
	if err := db.Model(record).Update("status", model.BackupRecordStatusSuccess).Error; err != nil {
		t.Fatal(err)
	}
	expect(node.Name, "NODE_HAS_BACKUPS")
	if err := db.Delete(record).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, node.ID, node.Name); err != nil {
		t.Fatal(err)
	}
	expect("", "NODE_NOT_FOUND")
}
