package backup

import (
	"errors"
	"strings"
	"unicode"
)

// ValidateDatabaseScope 用于任务配置及执行前检查。单库执行器不能静默扩大范围或只取第一项。
func ValidateDatabaseScope(kind, name string) error {
	kind = normalizeTaskType(kind)
	if kind == "mysql" || kind == "postgresql" {
		if strings.ContainsAny(name, ";\r\n\x00") {
			return errors.New("多库任务请仅使用英文逗号分隔库名")
		}
		hasName := false
		for _, part := range strings.Split(name, ",") {
			db := strings.TrimSpace(part)
			if db == "" {
				continue
			}
			hasName = true
			if kind == "mysql" && strings.HasPrefix(db, "-") {
				return errors.New("当前 MySQL 导出不支持以短横线开头的库名")
			}
			if kind == "postgresql" && (strings.Contains(db, "=") || strings.HasPrefix(strings.ToLower(db), "postgres://") || strings.HasPrefix(strings.ToLower(db), "postgresql://")) {
				return errors.New("PostgreSQL 请仅填写库名，连接信息应填写在主机、端口和账号字段")
			}
		}
		if !hasName {
			return errors.New("请至少填写一个数据库名称")
		}
		return nil
	}
	if kind != "mongodb" && kind != "saphana" {
		return nil
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, ",;\r\n\x00*") {
		return errors.New("MongoDB 和 SAP HANA 每项任务只能指定一个数据库，请按库拆分任务")
	}
	if kind == "mongodb" && strings.ContainsAny(name, ".\\/$ \"") {
		return errors.New("MongoDB 数据库名称不能包含集合名、路径或空格")
	}
	if kind == "saphana" {
		// hdbsql 的 FOR 子句使用普通标识符，同一名称还会用于生成归档文件名。
		for _, char := range name {
			if !unicode.IsLetter(char) && !unicode.IsDigit(char) && char != '_' {
				return errors.New("当前 SAP HANA 执行器的库名只支持字母、数字和下划线")
			}
		}
	}
	return nil
}

func singleDatabaseName(kind string, names []string, fallback string) (string, error) {
	// 保留内部直接调用者的默认行为。任务和 Agent 都会显式传入库名。
	if names == nil {
		return fallback, nil
	}
	name := strings.Join(names, ",")
	if err := ValidateDatabaseScope(kind, name); err != nil {
		return "", err
	}
	return strings.TrimSpace(name), nil
}

func normalizeDatabaseNames(items []string) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		for _, part := range strings.Split(item, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				result = append(result, trimmed)
			}
		}
	}
	return result
}
