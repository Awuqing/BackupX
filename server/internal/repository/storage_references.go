package repository

import (
	"context"
	"strconv"
	"time"
)

// StorageReferences 区分仍依赖配置的记录，以及原备份已清理、只保留复制历史的记录。
type StorageReferences struct {
	CanDelete       bool      `json:"canDelete"`
	ID              uint      `json:"id"`
	Name            string    `json:"name"`
	UpdatedAt       time.Time `json:"updatedAt"`
	TaskCount       int64     `json:"taskCount"`
	PrimaryCount    int64     `json:"primaryCount"`
	AdditionalCount int64     `json:"additionalCount"`
	ReplicaCount    int64     `json:"replicaCount"`
	RunningCount    int64     `json:"runningCount"`
	DetachedCount   int64     `json:"detachedCount"`
}

const storageRemovable = "task_count + primary_count + additional_count + replica_count + running_count = 0"

const storageTaskReferences = `storage_target_id = @target
	OR id IN (SELECT backup_task_id FROM backup_task_storage_targets WHERE storage_target_id = @target)
	OR instr(',' || replace(replication_target_ids, ' ', '') || ',', @token) > 0`

// 旧记录可能没有上传结果。只展开数组，并按备份编号统计成功的直写，不重复计入主存储。
const successfulAdditionalUpload = `storage_target_id <> @target AND EXISTS (
	SELECT 1 FROM json_each(CASE WHEN json_valid(storage_upload_results) THEN
		CASE WHEN json_type(storage_upload_results) = 'array' THEN storage_upload_results END
	END) AS dest
	WHERE CASE WHEN dest.type='object' THEN
		json_extract(dest.value,'$.storageTargetId') = @target
		AND lower(trim(json_extract(dest.value,'$.status'))) = 'success' END
)`

const storageReferenceCounts = `SELECT
	(SELECT count(*) FROM backup_tasks WHERE ` + storageTaskReferences + `) AS task_count,
	(SELECT count(*) FROM backup_records WHERE storage_target_id = @target) AS primary_count,
	(SELECT count(*) FROM backup_records WHERE ` + successfulAdditionalUpload + `) AS additional_count,
	(SELECT count(DISTINCT r.backup_record_id) FROM replication_records r
		WHERE r.dest_target_id = @target AND r.status = 'success'
		AND EXISTS (SELECT 1 FROM backup_records b WHERE b.id = r.backup_record_id)) AS replica_count,
	(SELECT count(*) FROM replication_records WHERE status='running'
		AND (dest_target_id = @target OR source_target_id = @target))
	+ (SELECT count(*) FROM backup_records WHERE status='running' AND storage_target_id <> @target
		AND instr(',' || planned_target_ids || ',', @token) > 0)
	+ (SELECT count(*) FROM restore_records WHERE status='running' AND source_target_id = @target) AS running_count`

func storageReferenceArgs(id uint) map[string]any {
	return map[string]any{"target": id, "token": "," + strconv.FormatUint(uint64(id), 10) + ","}
}

func (r *GormStorageTargetRepository) References(ctx context.Context, id uint) (*StorageReferences, error) {
	var stats StorageReferences
	err := r.db.WithContext(ctx).Raw(`SELECT t.id,t.name,t.updated_at,refs.*, (`+storageRemovable+`) AS can_delete,
		(SELECT count(DISTINCT r.backup_record_id) FROM replication_records r
			WHERE r.dest_target_id = @target AND r.status = 'success'
			AND NOT EXISTS (SELECT 1 FROM backup_records b WHERE b.id=r.backup_record_id)) AS detached_count
		FROM storage_targets t CROSS JOIN (`+storageReferenceCounts+`) AS refs
		WHERE t.id = @target`, storageReferenceArgs(id)).Scan(&stats).Error
	if err != nil || stats.ID == 0 {
		return nil, err
	}
	return &stats, nil
}
