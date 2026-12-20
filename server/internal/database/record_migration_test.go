package database

import (
	"database/sql"
	"path/filepath"
	"testing"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"github.com/glebarez/sqlite"
)

// 在只有旧版字段的非空表上连续启动，既不能覆盖历史归档，也不能把恢复确认补成已接受。
func TestRecordMigrationKeepsLegacySourceUnknown(t *testing.T) {
	cfg := config.DatabaseConfig{Path: filepath.Join(t.TempDir(), "legacy.db")}
	legacy, err := sql.Open(sqlite.DriverName, cfg.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		// 使用 v2.6.0 对应的 SQLite 建表语句，保留外键、默认值与原字段次序。
		"CREATE TABLE `backup_records` (`mysql_checkpoint` text,`id` integer PRIMARY KEY AUTOINCREMENT," +
			"`task_id` integer NOT NULL,`storage_target_id` integer NOT NULL,`node_id` integer DEFAULT 0," +
			"`status` text NOT NULL,`file_name` text,`file_size` integer NOT NULL DEFAULT 0,`checksum` text," +
			"`storage_path` text,`storage_transfer_mode` text,`storage_upload_results` text," +
			"`duration_seconds` integer NOT NULL DEFAULT 0,`locked` numeric NOT NULL DEFAULT false," +
			"`backup_kind` text NOT NULL DEFAULT \"full\",`base_record_id` integer NOT NULL DEFAULT 0," +
			"`manifest` text,`error_message` text,`log_content` text,`started_at` datetime NOT NULL," +
			"`completed_at` datetime,`created_at` datetime,`updated_at` datetime," +
			"CONSTRAINT `fk_backup_records_task` FOREIGN KEY (`task_id`) REFERENCES `backup_tasks`(`id`)," +
			"CONSTRAINT `fk_backup_records_storage_target` FOREIGN KEY (`storage_target_id`) REFERENCES `storage_targets`(`id`))",
		"CREATE TABLE `restore_records` (`restore_time` datetime,`id` integer PRIMARY KEY AUTOINCREMENT," +
			"`backup_record_id` integer NOT NULL,`task_id` integer NOT NULL,`node_id` integer DEFAULT 0," +
			"`target_path` text,`status` text NOT NULL,`error_message` text,`log_content` text," +
			"`duration_seconds` integer NOT NULL DEFAULT 0,`started_at` datetime NOT NULL," +
			"`completed_at` datetime,`triggered_by` text,`created_at` datetime,`updated_at` datetime," +
			"CONSTRAINT `fk_restore_records_backup_record` FOREIGN KEY (`backup_record_id`) REFERENCES `backup_records`(`id`)," +
			"CONSTRAINT `fk_restore_records_task` FOREIGN KEY (`task_id`) REFERENCES `backup_tasks`(`id`))",
		`INSERT INTO backup_records (id,task_id,storage_target_id,node_id,status,started_at,file_name,storage_path,checksum,locked,manifest,storage_upload_results)
		VALUES (7,3,2,5,'success','2025-06-10 10:00:00','a.tar','archive/a.tar','checksum',true,'{"entries":[]}','[]')`,
		`INSERT INTO restore_records (id,backup_record_id,task_id,node_id,status,started_at,target_path,log_content)
		VALUES (9,7,3,5,'success','2025-06-11 12:00:00','/restore','history')`,
	} {
		if _, err := legacy.ExecContext(t.Context(), stmt); err != nil {
			if closeErr := legacy.Close(); closeErr != nil {
				t.Error(closeErr)
			}
			t.Fatal(err)
		}
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db, err := Open(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		var b model.BackupRecord
		var r model.RestoreRecord
		if err := db.First(&b, 7).Error; err != nil {
			t.Error(err)
		}
		if err := db.First(&r, 9).Error; err != nil {
			t.Error(err)
		}
		if err := sqlDB.Close(); err != nil {
			t.Fatal(err)
		}
		if !b.Locked || b.SourceSnapshot != "" || b.PlannedTargetIDs != "" || b.TaskUpdatedAt != nil || b.Checksum != "checksum" || b.StoragePath != "archive/a.tar" || b.Manifest != `{"entries":[]}` || b.NodeID != 5 {
			t.Fatalf("backup changed: %+v", b)
		}
		if r.BackupRecordID != 7 || r.TargetPath != "/restore" || r.LogContent != "history" || r.TaskUpdatedAt != nil || r.HANAClearLogConfirmed || r.SourceTargetID != 0 || r.SourceTargetName != "" {
			t.Fatalf("restore changed: %+v", r)
		}
	}
}
