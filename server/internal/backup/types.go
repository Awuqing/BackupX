package backup

import (
	"context"
	"time"
)

type DatabaseSpec struct {
	Host        string
	Port        int
	User        string
	Password    string
	Names       []string
	Path        string
	ExtraConfig string // 类型特有配置，SQL Server 在执行节点解析
	// SAP HANA 特有字段（其他类型忽略）
	InstanceNumber string // 实例编号（从端口推断或手动指定）
	BackupLevel    string // "full"(默认) / "incremental" / "differential"
	BackupType     string // "data"(默认) / "log"
	BackupChannels int    // hdbsql 文件备份使用单个前缀（1）
	MaxRetries     int    // 最大重试次数（默认 3）
}

type TaskSpec struct {
	MySQLPITR         bool
	MySQLBase         *MySQLCheckpoint
	RestoreTime       time.Time
	ID                uint
	Name              string
	Type              string
	SourcePath        string
	SourcePaths       []string
	ExcludePatterns   []string
	Database          DatabaseSpec
	StorageTargetID   uint
	StorageTargetType string
	Compression       string
	Encrypt           bool
	RetentionDays     int
	MaxBackups        int
	StartedAt         time.Time
	TempDir           string
	// Differential 为 true 时执行差异备份：仅打包自 BaseManifest 以来新增/变更的条目，
	// 并记录被删除的路径。仅文件类型任务支持；BaseManifest 为空时回退为全量。
	Differential bool
	BaseManifest Manifest
	// SelectedPaths 非空时仅恢复这些归档相对路径（及其子项），用于按需（选择性）恢复；仅文件类型生效。
	SelectedPaths []string
	// RestoreTargetPath 为本机文件备份的解压目录或 SQLite 并排恢复的新库文件名。
	RestoreTargetPath string
	// NewDirectoryOnly 在开始写文件前独占创建指定的新目录，不复用已有路径。
	NewDirectoryOnly bool
}

type RunResult struct {
	MySQLCheckpoint *MySQLCheckpoint
	ArtifactPath    string
	FileName        string
	TempDir         string
	Size            int64
	StorageKey      string
	// Manifest 为全量备份产出的条目清单，供后续差异备份比对；差异备份运行时为 nil。
	Manifest *Manifest
	// ManifestDelta 仅由差异归档产出，与 Manifest 互斥。
	ManifestDelta *ManifestDelta
}

type LogEvent struct {
	RecordID  uint          `json:"recordId"`
	Sequence  int64         `json:"sequence"`
	Level     string        `json:"level"`
	Message   string        `json:"message"`
	Timestamp time.Time     `json:"timestamp"`
	Completed bool          `json:"completed"`
	Status    string        `json:"status"`
	Progress  *ProgressInfo `json:"progress,omitempty"`
}

// ProgressInfo 描述上传进度，通过 SSE 实时推送给前端。
type ProgressInfo struct {
	BytesSent  int64   `json:"bytesSent"`
	TotalBytes int64   `json:"totalBytes"`
	Percent    float64 `json:"percent"`
	SpeedBps   float64 `json:"speedBps"` // bytes/sec
	TargetName string  `json:"targetName"`
}

type LogWriter interface {
	WriteLine(message string)
}

type LogSink interface {
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
}

type NopLogWriter struct{}

func (NopLogWriter) WriteLine(string)      {}
func (NopLogWriter) Infof(string, ...any)  {}
func (NopLogWriter) Warnf(string, ...any)  {}
func (NopLogWriter) Errorf(string, ...any) {}

type BackupRunner interface {
	Type() string
	Run(ctx context.Context, task TaskSpec, writer LogWriter) (*RunResult, error)
	Restore(ctx context.Context, task TaskSpec, artifactPath string, writer LogWriter) error
}
