package repository

import (
	"time"

	"gorm.io/gorm"
)

// 列表只需要关联对象的显示字段，避免预加载文件清单、备份日志和配置密文。
func selectRecordName(db *gorm.DB) *gorm.DB {
	return db.Select("id", "name")
}

func selectBackupFile(db *gorm.DB) *gorm.DB {
	return db.Select("id", "file_name")
}

func filterOperationRecords(query *gorm.DB, taskID, backupID *uint, status string, from, to *time.Time) *gorm.DB {
	if taskID != nil {
		query = query.Where("task_id = ?", *taskID)
	}
	if backupID != nil {
		query = query.Where("backup_record_id = ?", *backupID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if from != nil {
		query = query.Where("started_at >= ?", from.UTC())
	}
	if to != nil {
		query = query.Where("started_at <= ?", to.UTC())
	}
	return query
}

func countRecordStatuses(query *gorm.DB) (map[string]int64, error) {
	var rows []struct {
		Status string
		Total  int64
	}
	if err := query.Select("status, COUNT(*) AS total").Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(rows))
	for _, row := range rows {
		counts[row.Status] = row.Total
	}
	return counts, nil
}
