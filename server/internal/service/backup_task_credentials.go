package service

import (
	"encoding/json"
	"strings"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
)

// 同一连接可以调整库名和计划。数据库端点和实际接收登录参数的执行位置必须保持不变。
func sameDatabaseLogin(old, next BackupTaskUpsertInput) bool {
	kind := normalizeBackupTaskType(old.Type)
	if kind != normalizeBackupTaskType(next.Type) ||
		strings.TrimSpace(old.DBHost) != strings.TrimSpace(next.DBHost) ||
		old.DBPort != next.DBPort || strings.TrimSpace(old.DBUser) != strings.TrimSpace(next.DBUser) ||
		old.NodeID != next.NodeID || strings.TrimSpace(old.NodePoolTag) != strings.TrimSpace(next.NodePoolTag) {
		return false
	}
	switch kind {
	case "saphana":
		a, _ := old.ExtraConfig["instanceNumber"].(string)
		b, _ := next.ExtraConfig["instanceNumber"].(string)
		return strings.TrimSpace(a) == strings.TrimSpace(b)
	case "sqlserver":
		// 与 VDI 执行端采用同一个结构体解码实例名和证书信任选项。
		a, err := sqlServerLoginOptions(old.ExtraConfig)
		if err != nil {
			return false
		}
		b, err := sqlServerLoginOptions(next.ExtraConfig)
		return err == nil && a == b
	default:
		return true
	}
}

func sqlServerLoginOptions(extra map[string]any) (backup.SQLServerOptions, error) {
	var options backup.SQLServerOptions
	encoded, err := json.Marshal(extra)
	if err != nil {
		return options, err
	}
	if err := json.Unmarshal(encoded, &options); err != nil {
		return options, err
	}
	return options, nil
}

func canReuseTaskPassword(task *model.BackupTask, input BackupTaskUpsertInput) bool {
	if task == nil || task.DBPasswordCiphertext == "" {
		return false
	}
	extra, err := decodeExtraConfig(task.ExtraConfig)
	if err != nil {
		return false
	}
	return sameDatabaseLogin(BackupTaskUpsertInput{
		Type: task.Type, DBHost: task.DBHost, DBPort: task.DBPort, DBUser: task.DBUser,
		NodeID: task.NodeID, NodePoolTag: task.NodePoolTag, ExtraConfig: extra,
	}, input)
}
