package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

type ProviderType = string

const (
	ProviderTypeLocalDisk   ProviderType = "local_disk"
	ProviderTypeGoogleDrive ProviderType = "google_drive"
	ProviderTypeS3          ProviderType = "s3"
	ProviderTypeWebDAV      ProviderType = "webdav"
	ProviderTypeAliyunOSS   ProviderType = "aliyun_oss"
	ProviderTypeTencentCOS  ProviderType = "tencent_cos"
	ProviderTypeQiniuKodo   ProviderType = "qiniu_kodo"
	ProviderTypeFTP         ProviderType = "ftp"
	ProviderTypeRclone      ProviderType = "rclone"
)

const (
	TypeLocalDisk   = string(ProviderTypeLocalDisk)
	TypeGoogleDrive = string(ProviderTypeGoogleDrive)
	TypeS3          = string(ProviderTypeS3)
	TypeWebDAV      = string(ProviderTypeWebDAV)
	TypeAliyunOSS   = string(ProviderTypeAliyunOSS)
	TypeTencentCOS  = string(ProviderTypeTencentCOS)
	TypeQiniuKodo   = string(ProviderTypeQiniuKodo)
	TypeFTP         = string(ProviderTypeFTP)
)

const (
	// TransferModeDirect lets an Agent write to a network-accessible backend.
	TransferModeDirect = "direct"
	// TransferModeMasterRelay streams an artifact through the authenticated
	// Agent API so a remote source can use storage mounted only on the Master.
	TransferModeMasterRelay = "master_relay"
)

type ObjectInfo struct {
	Key       string    `json:"key"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type StorageProvider interface {
	Type() ProviderType
	TestConnection(context.Context) error
	Upload(ctx context.Context, objectKey string, reader io.Reader, size int64, metadata map[string]string) error
	Download(ctx context.Context, objectKey string) (io.ReadCloser, error)
	Delete(ctx context.Context, objectKey string) error
	List(ctx context.Context, prefix string) ([]ObjectInfo, error)
}

// StorageRangeDownloader is an optional capability used by packed repository
// backups. Implementations return exactly the requested byte range when the
// backend supports ranged reads and may transparently fall back to a full read.
type StorageRangeDownloader interface {
	DownloadRange(ctx context.Context, objectKey string, offset, length int64) (io.ReadCloser, error)
}

type ProviderFactory interface {
	Type() ProviderType
	SensitiveFields() []string
	New(context.Context, map[string]any) (StorageProvider, error)
}

var ErrCapacityUnsupported = errors.New("storage backend does not support About")

// StorageAbout 是可选能力接口，支持查询远端存储空间。
// 并非所有后端都支持；MinIO 可通过专用监控接口查询集群容量。
type StorageAbout interface {
	About(ctx context.Context) (*StorageUsageInfo, error)
}

// StorageUsageInfo 描述远端存储的空间使用情况。
type StorageUsageInfo struct {
	Scope   string `json:"scope,omitempty"`   // minio_cluster 表示整个集群的物理容量
	Total   *int64 `json:"total,omitempty"`   // 总空间（字节）
	Used    *int64 `json:"used,omitempty"`    // 已用空间
	Free    *int64 `json:"free,omitempty"`    // 可用空间
	Objects *int64 `json:"objects,omitempty"` // 对象数量
}

func DecodeConfig[T any](raw map[string]any) (T, error) {
	var cfg T
	encoded, err := json.Marshal(raw)
	if err != nil {
		return cfg, fmt.Errorf("marshal config: %w", err)
	}
	if err := json.Unmarshal(encoded, &cfg); err != nil {
		return cfg, fmt.Errorf("decode config: %w", err)
	}
	return cfg, nil
}

func DecodeRawConfig[T any](raw json.RawMessage) (T, error) {
	var cfg T
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("decode config: %w", err)
	}
	return cfg, nil
}

func ParseProviderType(value string) ProviderType {
	return strings.TrimSpace(value)
}

type LocalDiskConfig struct {
	BasePath    string `json:"basePath"`
	MasterRelay bool   `json:"masterRelay"`
}

type S3Config struct {
	Endpoint          string `json:"endpoint"`
	Region            string `json:"region"`
	Bucket            string `json:"bucket"`
	AccessKeyID       string `json:"accessKeyId"`
	SecretAccessKey   string `json:"secretAccessKey"`
	ForcePathStyle    bool   `json:"forcePathStyle"`
	MinIOCapacity     bool   `json:"minioCapacity"`
	MinIOMetricsToken string `json:"minioMetricsToken"`
}

type WebDAVConfig struct {
	Endpoint string `json:"endpoint"`
	Username string `json:"username"`
	Password string `json:"password"`
	BasePath string `json:"basePath"`
}

type GoogleDriveConfig struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	RedirectURI  string `json:"redirectUri"`
	RedirectURL  string `json:"redirectUrl"`
	RefreshToken string `json:"refreshToken"`
	FolderID     string `json:"folderId"`
}

func (cfg GoogleDriveConfig) Normalize() GoogleDriveConfig {
	cfg.ClientID = strings.TrimSpace(cfg.ClientID)
	cfg.ClientSecret = strings.TrimSpace(cfg.ClientSecret)
	cfg.RedirectURI = strings.TrimSpace(cfg.RedirectURI)
	cfg.RedirectURL = strings.TrimSpace(cfg.RedirectURL)
	cfg.RefreshToken = strings.TrimSpace(cfg.RefreshToken)
	cfg.FolderID = strings.TrimSpace(cfg.FolderID)
	if cfg.RedirectURI == "" {
		cfg.RedirectURI = cfg.RedirectURL
	}
	if cfg.RedirectURL == "" {
		cfg.RedirectURL = cfg.RedirectURI
	}
	return cfg
}

type FTPConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	BasePath string `json:"basePath"`
	UseTLS   bool   `json:"useTLS"`
}

// StorageDirCleaner 是可选能力接口，支持清理空目录。
// 主要用于本地磁盘等文件系统类存储，对象存储通常不需要。
// 通过 type assertion 检测 provider 是否实现该接口。
type StorageDirCleaner interface {
	RemoveEmptyDirs(ctx context.Context, prefix string) error
}
