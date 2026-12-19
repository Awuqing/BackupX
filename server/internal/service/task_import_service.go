package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"backupx/server/internal/apperror"
	"backupx/server/internal/repository"
)

// Import 按上游优先创建，每项只写入一次。返回值仍与文件顺序一一对应，重名任务不覆盖。
func (s *TaskExportService) Import(ctx context.Context, payload ExportPayload) ([]ImportResult, error) {
	if payload.Version != "" && payload.Version != "v1" && payload.Version != "v2" {
		return nil, apperror.BadRequest("TASK_IMPORT_VERSION_INVALID", "仅支持 BackupX v1 或 v2 格式的任务配置", nil)
	}
	targets, err := s.targets.List(ctx)
	if err != nil {
		return nil, apperror.Internal("TASK_IMPORT_TARGETS_FAILED", "无法读取存储目标，请稍后重试", err)
	}
	targetIDs := make(map[string]uint, len(targets))
	for _, target := range targets {
		targetIDs[target.Name] = target.ID
	}
	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return nil, apperror.Internal("TASK_IMPORT_NODES_FAILED", "无法读取节点，请稍后重试", err)
	}
	nodeIDs := make(map[string]uint, len(nodes))
	for _, node := range nodes {
		nodeIDs[node.Name] = node.ID
	}
	tasks, err := s.taskRepo.List(ctx, repository.BackupTaskListOptions{DependenciesOnly: true})
	if err != nil {
		return nil, apperror.Internal("TASK_IMPORT_LIST_FAILED", "无法读取当前任务列表", err)
	}
	existing := make(map[string]uint, len(tasks))
	for _, task := range tasks {
		existing[task.Name] = task.ID
	}

	results := make([]ImportResult, len(payload.Tasks))
	rows := make(map[string]int, len(results))
	for i, task := range payload.Tasks {
		name := strings.TrimSpace(task.Name)
		result := ImportResult{Position: i + 1, Name: name}
		if name == "" {
			result.Error = "任务名称不能为空"
		} else if existing[name] != 0 {
			result.TaskID, result.Success, result.Skipped = existing[name], true, true
			result.Error = "已存在同名任务，跳过"
		} else if prior, ok := rows[name]; ok {
			result.Error = "文件内有同名任务，请使用不同名称"
			results[prior].Error = result.Error
		} else {
			rows[name] = i
		}
		results[i] = result
	}

	visiting := make([]bool, len(results))
	var visit func(int)
	visit = func(i int) {
		result := &results[i]
		if result.Success || result.Error != "" {
			return
		}
		if visiting[i] {
			result.Error = "上游任务存在循环依赖"
			return
		}
		visiting[i] = true
		task := payload.Tasks[i]
		task.Name = result.Name
		task.Type = normalizeBackupTaskType(task.Type)
		if reason := validateTaskReferences(task, targetIDs, nodeIDs); reason != "" {
			result.Error = reason
			return
		}
		deps := make([]uint, 0, len(task.DependsOnTaskNames))
		for _, raw := range task.DependsOnTaskNames {
			name := strings.TrimSpace(raw)
			if id := existing[name]; id != 0 {
				deps = append(deps, id)
				continue
			}
			upstream, ok := rows[name]
			if !ok {
				result.Error = fmt.Sprintf("找不到上游任务「%s」", name)
				return
			}
			visit(upstream)
			if result.Error != "" {
				return
			}
			if !results[upstream].Success {
				result.Error = fmt.Sprintf("上游任务「%s」未通过检查或创建失败", name)
				return
			}
			deps = append(deps, results[upstream].TaskID)
		}
		input := s.toUpsertInput(task, targetIDs, nodeIDs, deps)
		if reason := validateTemplateVariables(input); reason != "" {
			result.Error = reason
			return
		}
		detail, err := s.tasks.Create(ctx, input)
		if err != nil {
			result.Error = appErrorMessage(err)
			return
		}
		result.TaskID, result.Success = detail.ID, true
	}
	for i := range results {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		visit(i)
	}
	return results, nil
}

func validateTaskReferences(task ExportedTask, targets, nodes map[string]uint) string {
	if task.NodeName != "" && nodes[task.NodeName] == 0 {
		return fmt.Sprintf("找不到执行节点「%s」，不会切换到本机", task.NodeName)
	}
	for _, group := range [][]string{task.StorageTargetNames, task.ReplicationTargetNames} {
		for _, name := range group {
			if targets[name] == 0 {
				return fmt.Sprintf("找不到存储目标「%s」", name)
			}
		}
	}
	if utf8.RuneCountInString(task.NodePoolTag) > 64 || utf8.RuneCountInString(task.DBUser) > 100 {
		return "节点池标签或数据库用户名过长"
	}
	switch task.BackupMode {
	case "", "full", "differential", "repository":
	default:
		return "不支持的备份模式"
	}
	switch task.Compression {
	case "", "gzip", "zstd", "none":
	default:
		return "不支持的压缩策略"
	}
	if task.VerifyMode != "" && task.VerifyMode != "quick" && task.VerifyMode != "deep" {
		return "不支持的验证方式"
	}
	return ""
}
