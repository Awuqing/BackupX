package model

import "time"

const (
	BackupRecordStatusRunning  = "running"
	BackupRecordStatusSuccess  = "success"
	BackupRecordStatusDeleting = "deleting" // 已进入自动清理，不能再作为完整归档使用。
	BackupRecordStatusFailed   = "failed"
)

const (
	// BackupKindFull 全量归档；BackupKindDifferential 差异归档；
	// BackupKindRepository 为可独立恢复的 CDC 内容寻址快照。
	BackupKindBinlog       = "binlog"
	BackupKindFull         = "full"
	BackupKindDifferential = "differential"
	BackupKindRepository   = "repository"
)

type BackupRecord struct {
	// 仅在发起备份时写入。升级前的记录保持为空，不从现有任务推断历史来源。
	SourceSnapshot   string        `gorm:"column:source_snapshot;type:text;<-:create" json:"-"`
	TaskUpdatedAt    *time.Time    `gorm:"column:task_updated_at;<-:create" json:"-"`
	PlannedTargetIDs string        `gorm:"column:planned_target_ids;type:text;<-:create" json:"-"`
	MySQLCheckpoint  string        `gorm:"column:mysql_checkpoint;type:text" json:"-"`
	ID               uint          `gorm:"primaryKey" json:"id"`
	TaskID           uint          `gorm:"column:task_id;index;not null" json:"taskId"`
	Task             BackupTask    `json:"task,omitempty"`
	StorageTargetID  uint          `gorm:"column:storage_target_id;index;not null" json:"storageTargetId"`
	StorageTarget    StorageTarget `json:"storageTarget,omitempty"`
	// NodeID 执行该次备份的节点（0 = 本机 Master）。StorageTransferMode 进一步
	// 区分远程 Agent 直写与 Master 中转，避免在错误节点访问 local_disk。
	NodeID      uint   `gorm:"column:node_id;index;default:0" json:"nodeId"`
	Status      string `gorm:"size:20;index;not null" json:"status"`
	FileName    string `gorm:"column:file_name;size:255" json:"fileName"`
	FileSize    int64  `gorm:"column:file_size;not null;default:0" json:"fileSize"`
	Checksum    string `gorm:"column:checksum;size:64" json:"checksum"`
	StoragePath string `gorm:"column:storage_path;size:500" json:"storagePath"`
	// 空值表示旧版 Agent 直写；direct / master_relay 记录新协议的实际数据路径。
	StorageTransferMode  string `gorm:"column:storage_transfer_mode;size:20" json:"storageTransferMode,omitempty"`
	StorageUploadResults string `gorm:"column:storage_upload_results;type:text" json:"-"`
	DurationSeconds      int    `gorm:"column:duration_seconds;not null;default:0" json:"durationSeconds"`
	// Locked 保留锁定（法律保留）：为 true 时该备份不参与保留期/数量自动清理，
	// 且禁止手动删除，直到显式解锁。用于保护合规快照、迁移前基线等关键备份。
	Locked bool `gorm:"column:locked;not null;default:false;index" json:"locked"`
	// 自动轮转的归属快照和逐目标命令编号，不含存储凭据。
	RetentionPlan string `gorm:"type:text" json:"-"`
	// BackupKind 备份类型：full / differential / repository / binlog（MySQL 日志归档）。
	BackupKind string `gorm:"column:backup_kind;size:16;not null;default:'full';index" json:"backupKind"`
	// BaseRecordID 差异或 MySQL 日志备份依赖的全量记录 ID（全量记录为 0）。
	BaseRecordID uint `gorm:"column:base_record_id;index;not null;default:0" json:"baseRecordId"`
	// Manifest 文件清单（JSON）。全量和 CDC 存完整清单，差异仅存相对基线的变更，旧差异记录为空。
	Manifest     string     `gorm:"column:manifest;type:text" json:"-"`
	ErrorMessage string     `gorm:"column:error_message;size:2000" json:"errorMessage"`
	LogContent   string     `gorm:"column:log_content;type:text" json:"logContent"`
	StartedAt    time.Time  `gorm:"column:started_at;index;not null" json:"startedAt"`
	CompletedAt  *time.Time `gorm:"column:completed_at;index" json:"completedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

func (BackupRecord) TableName() string {
	return "backup_records"
}
