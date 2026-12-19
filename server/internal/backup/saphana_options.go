package backup

import (
	"encoding/json"
	"errors"
	"strings"
)

type SAPHANAOptions struct {
	ViaSystemDB    bool   `json:"viaSystemDB"` // 明确使用系统库凭据操作租户。旧配置仍直连任务数据库。
	InstanceNumber string `json:"instanceNumber"`
	BackupType     string `json:"backupType"`
	BackupLevel    string `json:"backupLevel"`
	BackupChannels int    `json:"backupChannels"`
	MaxAttempts    int    `json:"maxRetries"` // 兼容旧字段名，包含首次执行
}

// ValidateSAPHANAOptions 同时处理本地规格和 Agent 收到的扩展配置。
func ValidateSAPHANAOptions(db DatabaseSpec) (SAPHANAOptions, error) {
	opts := SAPHANAOptions{InstanceNumber: db.InstanceNumber, BackupType: db.BackupType, BackupLevel: db.BackupLevel, BackupChannels: db.BackupChannels, MaxAttempts: db.MaxRetries}
	if opts.BackupChannels == 0 {
		opts.BackupChannels = 1
	}
	if opts.MaxAttempts == 0 {
		opts.MaxAttempts = 3
	}
	if raw := strings.TrimSpace(db.ExtraConfig); raw != "" {
		if err := json.Unmarshal([]byte(raw), &opts); err != nil {
			return SAPHANAOptions{}, errors.New("SAP HANA 扩展配置格式错误")
		}
	}
	opts.InstanceNumber = strings.TrimSpace(opts.InstanceNumber)
	if opts.BackupChannels != 1 {
		return SAPHANAOptions{}, errors.New("SAP HANA 的 hdbsql 文件备份只接受单个路径前缀，请将通道数设为 1。并行传输可使用 Backint。")
	}
	if opts.MaxAttempts < 1 || opts.MaxAttempts > 10 {
		return SAPHANAOptions{}, errors.New("SAP HANA 最大尝试次数应在 1 到 10 之间")
	}
	if raw := strings.ToLower(strings.TrimSpace(opts.BackupType)); raw != "" && raw != normalizeBackupType(raw) {
		return SAPHANAOptions{}, errors.New("SAP HANA 备份内容应为 data 或 log")
	}
	if raw := strings.ToLower(strings.TrimSpace(opts.BackupLevel)); raw != "" && raw != normalizeBackupLevel(raw) {
		return SAPHANAOptions{}, errors.New("SAP HANA 备份级别无效")
	}
	opts.BackupType = normalizeBackupType(opts.BackupType)
	opts.BackupLevel = normalizeBackupLevel(opts.BackupLevel)
	return opts, nil
}

// ValidateRestore 只允许经在线系统库对离线租户发出一次恢复命令。
func (opts SAPHANAOptions) ValidateRestore(tenant string) error {
	if strings.EqualFold(strings.TrimSpace(tenant), "SYSTEMDB") {
		return errors.New("请通过 SAP HANA cockpit 或 recoverSys.py 离线恢复 SYSTEMDB")
	}
	if !opts.ViaSystemDB {
		return errors.New("恢复租户需使用明确配置的 SYSTEMDB 连接，请先核对系统库端口和凭据")
	}
	return nil
}
