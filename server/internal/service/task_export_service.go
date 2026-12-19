package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

// TaskExportService 管理备份任务的 JSON 导入 / 导出。
// 用途：
//  1. 集群迁移（旧 Master → 新 Master 的任务配置搬迁）
//  2. 灾备恢复（任务配置本地文件化，Master 宕机后重建）
//  3. 配置审计（版本化 Git 管理 JSON 快照）
//
// 出于安全考虑，导出/导入不包含任何敏感字段：
//   - 数据库密码（DBPasswordCiphertext）：不进入可下载的配置文件
//   - 存储目标具体配置：仅按 name 匹配现有目标，不搬运密钥
//   - 执行节点、存储及依赖均以名称引用，无法解析时须停止迁移该任务
type TaskExportService struct {
	tasks    *BackupTaskService
	taskRepo repository.BackupTaskRepository
	targets  repository.StorageTargetRepository
	nodes    repository.NodeRepository
}

func NewTaskExportService(
	tasks *BackupTaskService,
	taskRepo repository.BackupTaskRepository,
	targets repository.StorageTargetRepository,
	nodes repository.NodeRepository,
) *TaskExportService {
	return &TaskExportService{tasks: tasks, taskRepo: taskRepo, targets: targets, nodes: nodes}
}

// ExportedTask 导出格式：按名称引用存储/节点，不含敏感数据。
type ExportedTask struct {
	Name            string         `json:"name"`
	Type            string         `json:"type"`
	Enabled         bool           `json:"enabled"`
	CronExpr        string         `json:"cronExpr,omitempty"`
	SourcePath      string         `json:"sourcePath,omitempty"`
	SourcePaths     []string       `json:"sourcePaths,omitempty"`
	ExcludePatterns []string       `json:"excludePatterns,omitempty"`
	DBHost          string         `json:"dbHost,omitempty"`
	DBPort          int            `json:"dbPort,omitempty"`
	DBUser          string         `json:"dbUser,omitempty"`
	DBName          string         `json:"dbName,omitempty"`
	DBPath          string         `json:"dbPath,omitempty"`
	ExtraConfig     map[string]any `json:"extraConfig,omitempty"`
	// 按名称引用：导入时按名称查找对应 ID
	StorageTargetNames      []string `json:"storageTargetNames"`
	ReplicationTargetNames  []string `json:"replicationTargetNames,omitempty"`
	NodeName                string   `json:"nodeName,omitempty"`
	NodePoolTag             string   `json:"nodePoolTag,omitempty"`
	DependsOnTaskNames      []string `json:"dependsOnTaskNames,omitempty"`
	Tags                    string   `json:"tags,omitempty"`
	Compression             string   `json:"compression,omitempty"`
	Encrypt                 bool     `json:"encrypt,omitempty"`
	RetentionDays           *int     `json:"retentionDays,omitempty"`
	MaxBackups              *int     `json:"maxBackups,omitempty"`
	KeepDaily               int      `json:"keepDaily,omitempty"`
	KeepWeekly              int      `json:"keepWeekly,omitempty"`
	KeepMonthly             int      `json:"keepMonthly,omitempty"`
	KeepYearly              int      `json:"keepYearly,omitempty"`
	BackupMode              string   `json:"backupMode,omitempty"`
	DiffFullIntervalDays    int      `json:"diffFullIntervalDays,omitempty"`
	VerifyEnabled           bool     `json:"verifyEnabled,omitempty"`
	VerifyCronExpr          string   `json:"verifyCronExpr,omitempty"`
	VerifyMode              string   `json:"verifyMode,omitempty"`
	SLAHoursRPO             int      `json:"slaHoursRpo,omitempty"`
	AlertOnConsecutiveFails int      `json:"alertOnConsecutiveFails,omitempty"`
	MaintenanceWindows      string   `json:"maintenanceWindows,omitempty"`
}

// ExportPayload 导出整体结构，带元信息。
type ExportPayload struct {
	Version    string         `json:"version"`
	ExportedAt time.Time      `json:"exportedAt"`
	TaskCount  int            `json:"taskCount"`
	Tasks      []ExportedTask `json:"tasks"`
	Notice     string         `json:"notice"`
}

// ImportResult 导入单条结果，best-effort。
type ImportResult struct {
	Name    string `json:"name"`
	TaskID  uint   `json:"taskId,omitempty"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
	Skipped bool   `json:"skipped,omitempty"`
}

// Export 导出当前全部任务为 JSON。
// taskIDs 为空则导出全部；否则仅导出指定 ID。
func (s *TaskExportService) Export(ctx context.Context, taskIDs []uint) (*ExportPayload, error) {
	items, err := s.taskRepo.List(ctx, repository.BackupTaskListOptions{})
	if err != nil {
		return nil, apperror.Internal("TASK_EXPORT_LIST_FAILED", "无法获取任务列表", err)
	}
	targets, err := s.targets.List(ctx)
	if err != nil {
		return nil, apperror.Internal("TASK_EXPORT_TARGETS_FAILED", "无法读取存储目标，已停止导出", err)
	}
	targetNames := make(map[uint]string, len(targets))
	for _, target := range targets {
		targetNames[target.ID] = target.Name
	}
	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return nil, apperror.Internal("TASK_EXPORT_NODES_FAILED", "无法读取节点列表，已停止导出", err)
	}
	nodeNames := make(map[uint]string, len(nodes))
	for _, node := range nodes {
		nodeNames[node.ID] = node.Name
	}
	taskNames := map[uint]string{}
	for _, t := range items {
		taskNames[t.ID] = t.Name
	}
	idFilter := map[uint]bool{}
	for _, id := range taskIDs {
		idFilter[id] = true
	}
	exported := make([]ExportedTask, 0, len(items))
	for i := range items {
		item := items[i]
		if len(idFilter) > 0 && !idFilter[item.ID] {
			continue
		}
		et, err := s.toExported(&item, targetNames, nodeNames, taskNames)
		if err != nil {
			return nil, apperror.Conflict("TASK_EXPORT_INCOMPLETE", fmt.Sprintf("任务「%s」配置不完整，请检查来源、节点、存储和上游任务", item.Name), err)
		}
		exported = append(exported, et)
	}
	if len(idFilter) > 0 && len(exported) != len(idFilter) {
		return nil, apperror.Conflict("TASK_EXPORT_CHANGED", "所选任务已变化，请刷新后重试", nil)
	}
	return &ExportPayload{
		Version:    "v2",
		ExportedAt: time.Now().UTC(),
		TaskCount:  len(exported),
		Tasks:      exported,
		Notice:     "敏感字段（数据库密码、存储凭证）已排除，导入时按名称匹配节点和存储目标，数据库密码需重新填写。",
	}, nil
}

// Import 批量导入任务。best-effort：单条失败不阻断。
// 冲突策略：任务名重复则跳过（不覆盖）。
func (s *TaskExportService) Import(ctx context.Context, payload ExportPayload) ([]ImportResult, error) {
	// 预加载所有命名 → ID 映射
	targetsByName := map[string]uint{}
	if all, err := s.targets.List(ctx); err == nil {
		for _, t := range all {
			targetsByName[t.Name] = t.ID
		}
	}
	nodesByName := map[string]uint{}
	if all, err := s.nodes.List(ctx); err == nil {
		for _, n := range all {
			nodesByName[n.Name] = n.ID
		}
	}
	tasksByName := map[string]uint{}
	existing, err := s.taskRepo.List(ctx, repository.BackupTaskListOptions{})
	if err != nil {
		return nil, apperror.Internal("TASK_IMPORT_LIST_FAILED", "无法读取当前任务列表", err)
	}
	for _, t := range existing {
		tasksByName[t.Name] = t.ID
	}
	results := make([]ImportResult, 0, len(payload.Tasks))
	// 两阶段：先创建所有任务（忽略 DependsOn），再更新依赖
	created := map[string]uint{}
	for _, t := range payload.Tasks {
		if t.Name == "" {
			continue
		}
		if _, dup := tasksByName[t.Name]; dup {
			results = append(results, ImportResult{Name: t.Name, Skipped: true, Success: true, Error: "已存在同名任务，跳过"})
			continue
		}
		input := s.toUpsertInput(t, targetsByName, nodesByName, nil)
		detail, err := s.tasks.Create(ctx, input)
		if err != nil {
			results = append(results, ImportResult{Name: t.Name, Success: false, Error: appErrorMessage(err)})
			continue
		}
		created[t.Name] = detail.ID
		tasksByName[t.Name] = detail.ID
		results = append(results, ImportResult{Name: t.Name, TaskID: detail.ID, Success: true})
	}
	// 第二阶段：依赖链接（上游任务名 → 新 ID）
	for _, t := range payload.Tasks {
		if len(t.DependsOnTaskNames) == 0 {
			continue
		}
		id, ok := created[t.Name]
		if !ok {
			continue
		}
		deps := []uint{}
		for _, name := range t.DependsOnTaskNames {
			if depID, ok := tasksByName[name]; ok && depID != id {
				deps = append(deps, depID)
			}
		}
		if len(deps) == 0 {
			continue
		}
		input := s.toUpsertInput(t, targetsByName, nodesByName, deps)
		if _, err := s.tasks.Update(ctx, id, input); err != nil {
			// 已创建但依赖更新失败：降级为 warning，不影响任务本体
			for idx := range results {
				if results[idx].Name == t.Name {
					results[idx].Error = fmt.Sprintf("任务已创建，但依赖更新失败: %s", appErrorMessage(err))
					break
				}
			}
		}
	}
	return results, nil
}

func (s *TaskExportService) toExported(item *model.BackupTask, targetNames, nodeNames, taskNames map[uint]string) (ExportedTask, error) {
	sourcePaths, err := decodeSourcePaths(item.SourcePaths)
	if err != nil {
		return ExportedTask{}, err
	}
	excludes, err := decodeExcludePatterns(item.ExcludePatterns)
	if err != nil {
		return ExportedTask{}, err
	}
	extra, err := decodeExtraConfig(item.ExtraConfig)
	if err != nil {
		return ExportedTask{}, err
	}
	uploads, replicas, upstream := collectTargetIDs(item), parseUintCSV(item.ReplicationTargetIDs), parseUintCSV(item.DependsOnTaskIDs)
	storageNames := namesFromIDs(uploads, targetNames)
	replicationNames := namesFromIDs(replicas, targetNames)
	dependsOnNames := namesFromIDs(upstream, taskNames)
	nodeName := nodeNames[item.NodeID]
	if len(uploads) == 0 || len(storageNames) != len(uploads) || len(replicationNames) != len(replicas) || len(dependsOnNames) != len(upstream) || (item.NodeID > 0 && nodeName == "") {
		return ExportedTask{}, fmt.Errorf("unresolved references for task %d", item.ID)
	}
	return ExportedTask{
		Name:                    item.Name,
		Type:                    item.Type,
		Enabled:                 item.Enabled,
		CronExpr:                item.CronExpr,
		SourcePath:              item.SourcePath,
		SourcePaths:             sourcePaths,
		ExcludePatterns:         excludes,
		DBHost:                  item.DBHost,
		DBPort:                  item.DBPort,
		DBUser:                  item.DBUser,
		DBName:                  item.DBName,
		DBPath:                  item.DBPath,
		ExtraConfig:             transferableOptions(item.Type, extra),
		StorageTargetNames:      storageNames,
		ReplicationTargetNames:  replicationNames,
		NodeName:                nodeName,
		NodePoolTag:             item.NodePoolTag,
		DependsOnTaskNames:      dependsOnNames,
		Tags:                    item.Tags,
		Compression:             item.Compression,
		Encrypt:                 item.Encrypt,
		RetentionDays:           &item.RetentionDays,
		MaxBackups:              &item.MaxBackups,
		KeepDaily:               item.KeepDaily,
		KeepWeekly:              item.KeepWeekly,
		KeepMonthly:             item.KeepMonthly,
		KeepYearly:              item.KeepYearly,
		BackupMode:              item.BackupMode,
		DiffFullIntervalDays:    item.DiffFullIntervalDays,
		VerifyEnabled:           item.VerifyEnabled,
		VerifyCronExpr:          item.VerifyCronExpr,
		VerifyMode:              item.VerifyMode,
		SLAHoursRPO:             item.SLAHoursRPO,
		AlertOnConsecutiveFails: item.AlertOnConsecutiveFails,
		MaintenanceWindows:      item.MaintenanceWindows,
	}, nil
}

// 仅迁移运行器使用的非敏感选项，避免把未知扩展中的凭据打进可下载文件。
func transferableOptions(kind string, options map[string]any) map[string]any {
	var keys []string
	switch normalizeBackupTaskType(kind) {
	case "mysql":
		keys = []string{"mysqlPitr", "fullIntervalHours"}
	case "sqlserver":
		keys = []string{"instanceName", "trustServerCertificate"}
	case "saphana":
		keys = []string{"instanceNumber", "backupLevel", "backupType", "backupChannels", "maxRetries"}
	}
	out := make(map[string]any)
	for _, key := range keys {
		switch value := options[key].(type) {
		case string, bool, float64:
			out[key] = value
		}
	}
	return out
}

func (s *TaskExportService) toUpsertInput(t ExportedTask, targetsByName, nodesByName map[string]uint, deps []uint) BackupTaskUpsertInput {
	policy := DefaultBackupTaskInput()
	if t.RetentionDays != nil {
		policy.RetentionDays = *t.RetentionDays
	}
	if t.MaxBackups != nil {
		policy.MaxBackups = *t.MaxBackups
	}
	return BackupTaskUpsertInput{
		Name:                    t.Name,
		Type:                    t.Type,
		Enabled:                 t.Enabled,
		CronExpr:                t.CronExpr,
		SourcePath:              t.SourcePath,
		SourcePaths:             t.SourcePaths,
		ExcludePatterns:         t.ExcludePatterns,
		DBHost:                  t.DBHost,
		DBPort:                  t.DBPort,
		DBUser:                  t.DBUser,
		DBName:                  t.DBName,
		DBPath:                  t.DBPath,
		ExtraConfig:             t.ExtraConfig,
		StorageTargetIDs:        idsFromNames(t.StorageTargetNames, targetsByName),
		ReplicationTargetIDs:    idsFromNames(t.ReplicationTargetNames, targetsByName),
		NodeID:                  nodesByName[t.NodeName],
		NodePoolTag:             t.NodePoolTag,
		Tags:                    t.Tags,
		Compression:             t.Compression,
		Encrypt:                 t.Encrypt,
		RetentionDays:           policy.RetentionDays,
		MaxBackups:              policy.MaxBackups,
		KeepDaily:               t.KeepDaily,
		KeepWeekly:              t.KeepWeekly,
		KeepMonthly:             t.KeepMonthly,
		KeepYearly:              t.KeepYearly,
		BackupMode:              t.BackupMode,
		DiffFullIntervalDays:    t.DiffFullIntervalDays,
		VerifyEnabled:           t.VerifyEnabled,
		VerifyCronExpr:          t.VerifyCronExpr,
		VerifyMode:              t.VerifyMode,
		SLAHoursRPO:             t.SLAHoursRPO,
		AlertOnConsecutiveFails: t.AlertOnConsecutiveFails,
		MaintenanceWindows:      t.MaintenanceWindows,
		DependsOnTaskIDs:        deps,
	}
}

func namesFromIDs(ids []uint, lookup map[uint]string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if name, ok := lookup[id]; ok && strings.TrimSpace(name) != "" {
			out = append(out, name)
		}
	}
	return out
}

func idsFromNames(names []string, lookup map[string]uint) []uint {
	out := make([]uint, 0, len(names))
	for _, name := range names {
		if id, ok := lookup[name]; ok {
			out = append(out, id)
		}
	}
	return out
}
