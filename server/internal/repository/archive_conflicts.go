package repository

import (
	"context"
	"strings"
)

// 旧版归档名只有秒级时间。以存储目标和实际对象路径为准，跨任务检查，
// 同时保留原记录已清理的独立副本。重复上传同一记录不形成新的归属。
const archiveLocations = `WITH locations(record_id, target_id, object_path, replica) AS (
 SELECT id, storage_target_id, trim(storage_path), 0 FROM backup_records
 WHERE storage_target_id > 0 AND trim(storage_path) <> ''
 AND (status <> 'failed' OR trim(coalesce(storage_upload_results, '')) = '')
 UNION ALL
 SELECT b.id, json_extract(dest.value,'$.storageTargetId'),
   coalesce(nullif(trim(json_extract(dest.value,'$.storagePath')),''),trim(b.storage_path)), 0
 FROM backup_records b, json_each(CASE WHEN json_valid(b.storage_upload_results) THEN
   CASE WHEN json_type(b.storage_upload_results)='array' THEN b.storage_upload_results END
 END) dest
 WHERE CASE WHEN dest.type='object' THEN
   json_type(dest.value,'$.storageTargetId')='integer'
   AND json_extract(dest.value,'$.storageTargetId') > 0
   AND lower(trim(json_extract(dest.value,'$.status')))='success' END
 UNION ALL
 SELECT backup_record_id, dest_target_id, trim(storage_path), 1 FROM replication_records
 WHERE status IN ('running','success') AND dest_target_id > 0 AND trim(storage_path) <> ''
)`

const archiveConflicts = archiveLocations + `, shared AS (
 SELECT target_id, object_path, min(record_id) AS first_id, max(record_id) AS last_id
 FROM locations WHERE object_path <> ''
 GROUP BY target_id, object_path
 HAVING min(record_id) <> max(record_id) OR min(replica) <> max(replica)
), collisions AS (
 SELECT DISTINCT l.record_id, l.target_id, l.replica,
   CASE WHEN l.record_id = s.first_id THEN s.last_id ELSE s.first_id END AS other_id
 FROM locations l JOIN shared s USING (target_id, object_path)
)`

// ArchiveConflict 只返回定位记录的编号。一个位置有多条引用时，OtherID 为其中一条。
type ArchiveConflict struct {
	RecordID uint `json:"recordId"`
	TargetID uint `json:"targetId"`
	OtherID  uint `json:"otherId"`
	Replica  bool `json:"replica"`
	TaskID   uint `json:"taskId,omitempty"`
}

func (r *GormBackupRecordRepository) ArchiveConflicts(ctx context.Context) ([]ArchiveConflict, error) {
	var rows []ArchiveConflict
	err := r.db.WithContext(ctx).Raw(archiveConflicts + `
  SELECT c.record_id, c.target_id, c.replica, c.other_id, b.task_id
  FROM collisions c LEFT JOIN backup_records b ON b.id = c.record_id
  ORDER BY c.record_id, c.target_id, c.replica, c.other_id`).Scan(&rows).Error
	return rows, err
}

// SharedArchiveTargets 每批清理只查一次。清理原备份不移除异步复制的对象。
func (r *GormBackupRecordRepository) SharedArchiveTargets(ctx context.Context) (map[uint]uint, error) {
	rows, err := r.ArchiveConflicts(ctx)
	if err != nil {
		return nil, err
	}
	targets := make(map[uint]uint)
	for _, row := range rows {
		if !row.Replica && targets[row.RecordID] == 0 {
			targets[row.RecordID] = row.TargetID
		}
	}
	return targets, nil
}

// ReplicationDestinationTaken 允许刷新本记录的副本，但不能覆盖任何直写或其他记录的副本。
func (r *GormBackupRecordRepository) ReplicationDestinationTaken(ctx context.Context, recordID, targetID uint, path string) (bool, error) {
	var taken bool
	err := r.db.WithContext(ctx).Raw(archiveLocations+`
   SELECT EXISTS(SELECT 1 FROM locations WHERE target_id=? AND object_path=?
   AND (replica=0 OR record_id<>?))`, targetID, strings.TrimSpace(path), recordID).Scan(&taken).Error
	return taken, err
}
