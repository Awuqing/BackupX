package database

import (
	"path/filepath"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestUnassignedTaskNodesSurviveUpgradeAndRebinding(t *testing.T) {
	cfg := config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "legacy.db")}
	legacy, err := gorm.Open(sqlite.Open(cfg.Path))
	if err != nil {
		t.Fatal(err)
	}
	closeDB := func(db *gorm.DB) {
		t.Helper()
		conn, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := legacy.AutoMigrate(&model.BackupTask{}); err != nil {
		t.Fatal(err)
	}
	remote := model.Node{Name: "remote", Token: "test-node"}
	target := model.StorageTarget{Name: "target", Type: "local_disk", ConfigCiphertext: "{}"}
	if err := legacy.Create(&remote).Error; err != nil {
		t.Fatal(err)
	}
	if err := legacy.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	tasks := []model.BackupTask{
		{Name: "master", StorageTargetID: target.ID},
		{Name: "pool", StorageTargetID: target.ID, NodePoolTag: "db"},
		{Name: "fixed", StorageTargetID: target.ID, NodeID: remote.ID},
	}
	if err := legacy.Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	check := func(db *gorm.DB, want int) {
		t.Helper()
		var count int
		if err := db.Raw("SELECT count(*) FROM pragma_foreign_key_check('backup_tasks') WHERE parent='nodes'").Scan(&count).Error; err != nil || count != want {
			t.Fatalf("invalid node references: %d, want %d, err %v", count, want, err)
		}
	}
	check(legacy, 2)
	closeDB(legacy)
	openAndCheck := func() *gorm.DB {
		t.Helper()
		db, err := Open(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		check(db, 0)
		var loaded []model.BackupTask
		if err := db.Order("id").Find(&loaded).Error; err != nil || len(loaded) != len(tasks) {
			t.Fatalf("load tasks: %d, %v", len(loaded), err)
		}
		for j, old := range tasks {
			got := loaded[j]
			if got.ID != old.ID || got.NodeID != old.NodeID || got.NodePoolTag != old.NodePoolTag || !got.UpdatedAt.Equal(old.UpdatedAt) {
				t.Fatalf("changed routing or revision for task %d", old.ID)
			}
		}
		return db
	}
	closeDB(openAndCheck())
	db := openAndCheck()
	defer closeDB(db)
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	if err := db.Exec("PRAGMA foreign_keys=ON").Error; err != nil {
		t.Fatal(err)
	}
	task := model.BackupTask{Name: "new", StorageTargetID: target.ID}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{remote.ID, 0} {
		if err := db.Model(&task).UpdateColumn("node_id", id).Error; err != nil {
			t.Fatal(err)
		}
		var current model.BackupTask
		if err := db.First(&current, task.ID).Error; err != nil || current.NodeID != id {
			t.Fatalf("rebind: %d, want %d, err %v", current.NodeID, id, err)
		}
	}
	check(db, 0)
}
