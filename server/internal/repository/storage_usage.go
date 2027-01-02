package repository

import "context"

type BackupStorageUsageItem struct {
	StorageTargetID uint `json:"storageTargetId"`
	StorageAmounts
}

type StorageAmounts struct {
	RecordCount     int64 `json:"recordCount"`
	AdditionalCount int64 `json:"additionalCount"`
	ReplicaCount    int64 `json:"replicaCount"`
	PrimaryBytes    int64 `json:"primaryBytes"`
	AdditionalBytes int64 `json:"additionalBytes"`
	ReplicaBytes    int64 `json:"replicaBytes"`
	TotalSize       int64 `json:"totalSize"`
}

// 一条备份在同一目标只计一次，主存储优先于其他直写和异步复制。
// 主记录数与列表保持一致，失败及运行中的记录不占配额。CDC 以快照逻辑大小计量。
// 只统计仍有原始记录的副本，重新复制相同备份时可扣除即将覆盖的副本。
const storageUsageQuery = `WITH locations AS (
	SELECT id AS record_id, storage_target_id AS target_id, 1 AS kind,
		CASE WHEN status IN ('success','deleting') THEN max(file_size,0) ELSE 0 END AS bytes
	FROM backup_records
	WHERE @target = 0 OR storage_target_id = @target
	UNION ALL
	SELECT b.id, json_extract(dest.value,'$.storageTargetId'), 2, max(b.file_size,0)
	FROM backup_records b, json_each(CASE WHEN json_valid(b.storage_upload_results) THEN
		CASE WHEN json_type(b.storage_upload_results)='array' THEN b.storage_upload_results END
	END) dest
	WHERE CASE WHEN dest.type='object' THEN
		json_type(dest.value,'$.storageTargetId')='integer'
		AND json_extract(dest.value,'$.storageTargetId') > 0
		AND json_extract(dest.value,'$.storageTargetId') <> b.storage_target_id
		AND (@target = 0 OR json_extract(dest.value,'$.storageTargetId') = @target)
		AND lower(trim(json_extract(dest.value,'$.status')))='success' END
	UNION ALL
	SELECT r.backup_record_id, r.dest_target_id, 3, max(r.file_size,b.file_size,0)
	FROM replication_records r JOIN backup_records b ON b.id=r.backup_record_id
	WHERE r.status='success' AND (@target = 0 OR r.dest_target_id = @target)
		AND r.backup_record_id <> @replacing
), unique_locations AS (
	SELECT record_id,target_id,min(kind) AS kind,max(bytes) AS bytes FROM locations
	GROUP BY record_id,target_id
)
SELECT target_id AS storage_target_id, sum(kind=1) AS record_count,
	sum(kind=2) AS additional_count, sum(kind=3) AS replica_count,
	sum(CASE WHEN kind=1 THEN bytes ELSE 0 END) AS primary_bytes,
	sum(CASE WHEN kind=2 THEN bytes ELSE 0 END) AS additional_bytes,
	sum(CASE WHEN kind=3 THEN bytes ELSE 0 END) AS replica_bytes,
	sum(bytes) AS total_size
FROM unique_locations GROUP BY target_id ORDER BY target_id`

func (r *GormBackupRecordRepository) StorageUsage(ctx context.Context) ([]BackupStorageUsageItem, error) {
	var items []BackupStorageUsageItem
	err := r.db.WithContext(ctx).Raw(storageUsageQuery, map[string]any{"target": 0, "replacing": 0}).Scan(&items).Error
	return items, err
}

func (r *GormBackupRecordRepository) TargetStorageUsage(ctx context.Context, id, replacingReplica uint) (BackupStorageUsageItem, error) {
	usage := BackupStorageUsageItem{StorageTargetID: id}
	err := r.db.WithContext(ctx).Raw(storageUsageQuery, map[string]any{"target": id, "replacing": replacingReplica}).Scan(&usage).Error
	return usage, err
}
