package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestInspectArchiveConflictsBeforeUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "历史 #1.db")
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	handle, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := handle.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, stmt := range []string{
		"CREATE TABLE backup_records(id INTEGER PRIMARY KEY,task_id INTEGER,storage_target_id INTEGER,storage_path TEXT,status TEXT,storage_upload_results TEXT)",
		"CREATE TABLE replication_records(backup_record_id INTEGER,dest_target_id INTEGER,storage_path TEXT,status TEXT)",
		"INSERT INTO backup_records VALUES(19,1,7,'private-archive','success',NULL)",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	var output strings.Builder
	inspect := func(check bool) error {
		output.Reset()
		return withExistingDatabase(path, false, func(read *gorm.DB) error { return inspectArchiveConflicts(read, &output, check) })
	}
	if err := inspect(true); err != nil || !strings.Contains(output.String(), "未发现") {
		t.Fatalf("clean: %v %q", err, output.String())
	}
	if err := db.Exec("INSERT INTO replication_records VALUES(33,7,'private-archive','success')").Error; err != nil {
		t.Fatal(err)
	}
	for _, check := range []bool{true, false} {
		err := inspect(check)
		if (err != nil) != check || strings.Contains(output.String(), "private-archive") || !strings.Contains(output.String(), "#19（直写）") || !strings.Contains(output.String(), "#33（副本）") || !strings.Contains(output.String(), "存储目标 #7") {
			t.Fatalf("check=%v err %v: %q", check, err, output.String())
		}
	}
	var n int
	if err := db.Raw("SELECT count(*) FROM sqlite_master WHERE type='table'").Scan(&n).Error; err != nil || n != 2 {
		t.Fatalf("schema changed: %d %v", n, err)
	}
}
