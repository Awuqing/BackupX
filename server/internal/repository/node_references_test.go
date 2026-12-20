package repository

import (
	"errors"
	"testing"

	"backupx/server/internal/model"
)

func TestNodeReferencesGuardLateWrites(t *testing.T) {
	db := openTestNodeDB(t)
	if err := db.AutoMigrate(&model.BackupTask{}, &model.BackupRecord{}, &model.RestoreRecord{}, &model.AgentCommand{}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	repo := NewNodeRepository(db)
	local := &model.Node{Name: "master", IsLocal: true, Token: "local"}
	if err := repo.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.DeleteIfUnused(ctx, local.ID, local.Name); err != nil || ok {
		t.Fatalf("local delete: %t %v", ok, err)
	}
	if refs, err := repo.References(ctx, local.ID); err != nil || refs == nil || refs.CanDelete || !refs.IsLocal {
		t.Fatalf("local preview: %+v %v", refs, err)
	}
	if refs, err := repo.References(ctx, 88); err != nil || refs != nil {
		t.Fatalf("unknown node: %+v %v", refs, err)
	}
	for _, kind := range []string{"fixed", "retained", "running", "restore", "pending", "dispatched", "finished"} {
		t.Run(kind, func(t *testing.T) {
			node := &model.Node{Name: kind, Token: "test-" + kind}
			if err := repo.Create(ctx, node); err != nil {
				t.Fatal(err)
			}
			initial, err := repo.References(ctx, node.ID)
			if err != nil || initial == nil || !initial.CanDelete {
				t.Fatalf("initial preview: %+v %v", initial, err)
			}
			if ok, err := repo.DeleteIfUnused(ctx, node.ID, "old name"); err != nil || ok {
				t.Fatalf("stale name: %t %v", ok, err)
			}
			insert := func(item any) {
				t.Helper()
				if err := db.Create(item).Error; err != nil {
					t.Fatal(err)
				}
			}
			want := *initial
			want.CanDelete = false
			switch kind {
			case "fixed":
				insert(&model.BackupTask{Name: "bound", NodeID: node.ID})
				want.TaskCount = 1
			case "retained":
				insert(&model.BackupRecord{NodeID: node.ID, Status: "success", Locked: true})
				want.BackupCount = 1
			case "running":
				insert(&model.BackupRecord{NodeID: node.ID, Status: "running"})
				want.RunningCount = 1
			case "restore":
				insert(&model.RestoreRecord{NodeID: node.ID, Status: "running"})
				want.RestoreCount = 1
			case "pending", "dispatched":
				insert(&model.AgentCommand{NodeID: node.ID, Status: kind})
				want.CommandCount = 1
			case "finished":
				insert(&model.BackupRecord{NodeID: node.ID, Status: "failed"})
				insert(&model.RestoreRecord{NodeID: node.ID, Status: "success"})
				insert(&model.AgentCommand{NodeID: node.ID, Status: "success"})
				want.CanDelete = true
			}
			got, err := repo.References(ctx, node.ID)
			if err != nil || got == nil || *got != want {
				t.Fatalf("preview: %+v, expected %+v, %v", got, want, err)
			}
			if ok, err := repo.DeleteIfUnused(ctx, initial.ID, initial.Name); err != nil || ok != want.CanDelete {
				t.Fatalf("delete after reference change: %t %v", ok, err)
			}
			if after, err := repo.FindByID(ctx, node.ID); err != nil || (after == nil) != want.CanDelete {
				t.Fatalf("unexpected node after delete, err=%v", err)
			}
		})
	}
}

func TestTasksCannotRecreateRemovedNodes(t *testing.T) {
	ctx := t.Context()
	repo := newBackupTaskTestRepository(t)
	task := &model.BackupTask{Name: "local", StorageTargetID: 1}
	if err := repo.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	removed := model.Node{ID: 91, Name: "removed", Token: "previous"}
	task.NodeID, task.Node = removed.ID, removed
	if err := repo.Update(ctx, task); !errors.Is(err, ErrNodeMissing) {
		t.Fatalf("updated task with missing node: %v", err)
	}
	if err := repo.Create(ctx, &model.BackupTask{Name: "stale", StorageTargetID: 1, NodeID: removed.ID, Node: removed}); !errors.Is(err, ErrNodeMissing) {
		t.Fatalf("created task on missing node: %v", err)
	}
	if stored, err := repo.FindByID(ctx, task.ID); err != nil || stored == nil || stored.NodeID != 0 {
		t.Fatalf("original task changed: %v", err)
	}
	if stale, err := repo.FindByName(ctx, "stale"); err != nil || stale != nil {
		t.Fatalf("stale task survived: %v", err)
	}
	if node, err := NewNodeRepository(repo.db).FindByID(ctx, removed.ID); err != nil || node != nil {
		t.Fatalf("removed node recreated: %v", err)
	}
}
