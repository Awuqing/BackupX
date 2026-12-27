package model

import "time"

// RestoreRecord 代表一次恢复执行，用于审计、实时日志与列表页。
// 每次从 BackupRecord 触发恢复都会产生独立 RestoreRecord，与 BackupRecord 一对多。
const (
	RestoreRecordStatusRunning = "running"
	RestoreRecordStatusSuccess = "success"
	RestoreRecordStatusFailed  = "failed"
)

type RestoreRecord struct {
	RestoreTime    *time.Time   `gorm:"column:restore_time" json:"restoreTime,omitempty"`
	ID             uint         `gorm:"primaryKey" json:"id"`
	BackupRecordID uint         `gorm:"column:backup_record_id;index;not null" json:"backupRecordId"`
	BackupRecord   BackupRecord `json:"backupRecord,omitempty"`
	TaskID         uint         `gorm:"column:task_id;index;not null" json:"taskId"`
	Task           BackupTask   `json:"task,omitempty"`
	// 恢复排队时关联的配置版本。旧记录为空，运行摘要更新不改变此版本。
	HANAClearLogConfirmed bool       `gorm:"column:hana_clear_log_confirmed;not null;default:false" json:"hanaClearLogConfirmed,omitempty"`
	TaskUpdatedAt         *time.Time `gorm:"column:task_updated_at" json:"-"`
	NodeID                uint       `gorm:"column:node_id;index;default:0" json:"nodeId"`
	// 手动指定副本时记录实际来源。零值表示沿用链上每个归档的原始目标。
	SourceTargetID   uint   `gorm:"column:source_target_id;not null;default:0" json:"sourceTargetId,omitempty"`
	SourceTargetName string `gorm:"column:source_target_name;size:128;not null;default:''" json:"sourceTargetName,omitempty"`
	// 只保存选择范围计数，不另行存储文件名。升级前的记录没有这项信息。
	SelectedPathCount int  `gorm:"column:selected_path_count;not null;default:0" json:"selectedPathCount,omitempty"`
	NewDirectoryOnly  bool `gorm:"column:new_directory_only;not null;default:false" json:"newDirectoryOnly,omitempty"`
	// TargetPath 为本机文件恢复目录或 SQLite 新文件路径；空 = 恢复到原始位置。
	TargetPath      string     `gorm:"column:target_path;size:500" json:"targetPath"`
	Status          string     `gorm:"size:20;index;not null" json:"status"`
	ErrorMessage    string     `gorm:"column:error_message;size:2000" json:"errorMessage"`
	LogContent      string     `gorm:"column:log_content;type:text" json:"logContent"`
	DurationSeconds int        `gorm:"column:duration_seconds;not null;default:0" json:"durationSeconds"`
	StartedAt       time.Time  `gorm:"column:started_at;index;not null" json:"startedAt"`
	CompletedAt     *time.Time `gorm:"column:completed_at;index" json:"completedAt,omitempty"`
	TriggeredBy     string     `gorm:"column:triggered_by;size:100" json:"triggeredBy"`
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
}

func (RestoreRecord) TableName() string {
	return "restore_records"
}
