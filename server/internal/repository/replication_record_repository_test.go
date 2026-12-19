package repository

import (
	"testing"

	"backupx/server/internal/model"
)

func TestLatestForRestoreUsesLastAttemptPerRecordAndDestination(t *testing.T) {
	restores, id := newRestoreRecordTestRepository(t)
	db := restores.db
	repo := NewReplicationRecordRepository(db)
	ctx := t.Context()
	for _, name := range []string{"a", "b", "c", "d"} {
		if err := db.Create(&model.StorageTarget{Name: name, Type: "local_disk", Enabled: true, ConfigCiphertext: "{}"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	first := model.BackupRecord{}
	if err := db.First(&first, id).Error; err != nil {
		t.Fatal(err)
	}
	second := first
	second.ID = 0
	if err := db.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	insert := func(backupID, targetID uint, status string) uint {
		t.Helper()
		row := model.ReplicationRecord{BackupRecordID: backupID, TaskID: first.TaskID, SourceTargetID: first.StorageTargetID, DestTargetID: targetID, Status: status, StoragePath: first.StoragePath, FileSize: first.FileSize, Checksum: "fixture"}
		if err := repo.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
		return row.ID
	}
	for _, dst := range []uint{2, 3, 4, 5} {
		insert(id, dst, "success")
	}
	insert(id, 2, "failed")
	insert(id, 3, "running")
	last := insert(id, 4, "success")
	other := insert(second.ID, 2, "success")
	rows, err := repo.LatestForRestore(ctx, []uint{id})
	if err != nil || len(rows) != 2 || rows[0].DestTargetID != 5 || rows[1].ID != last || rows[1].Checksum != "fixture" {
		t.Fatalf("latest: %#v %v", rows, err)
	}
	rows, err = repo.LatestForRestore(ctx, []uint{id, second.ID})
	if err != nil || len(rows) != 3 || rows[2].ID != other {
		t.Fatalf("chain: %#v %v", rows, err)
	}
	if rows, err = repo.LatestForRestore(ctx, nil); err != nil || len(rows) != 0 {
		t.Fatal("empty chain returned copies")
	}
}
