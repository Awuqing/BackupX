package repository

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

// 与需要及时清空的命令参数分开持久化。只有当前计划中的命令可确认对应副本。
type retentionPlan struct {
	TaskID, NodeID uint
	Objects        []model.BackupObject
	Commands       map[uint]uint // 存储目标 -> 当前命令
}

var errRetentionChanged = errors.New("backup retention eligibility or ownership changed")

// 领取可能晚于派发很久。在同一事务内复查保护条件和原始归属，避免把过期的
// 删除请求交给节点，或用旧回执删除已改变的记录。
func retentionRecord(tx *gorm.DB, id, nodeID uint) (*model.BackupRecord, *retentionPlan, error) {
	ctx := tx.Statement.Context
	records := NewBackupRecordRepository(tx)
	ok, err := records.CanRemove(ctx, id)
	if err != nil || !ok {
		return nil, nil, err
	}
	var row model.BackupRecord
	if err := tx.Omit("Manifest", "LogContent").First(&row, id).Error; err != nil {
		return nil, nil, err
	}
	if nodeID == 0 || nodeID != row.NodeID || row.Status != model.BackupRecordStatusSuccess || row.BackupKind == model.BackupKindRepository {
		return nil, nil, nil
	}
	if row.BackupKind == model.BackupKindFull {
		n, err := records.CountDependentDifferentials(ctx, id)
		if err != nil || n > 0 {
			return nil, nil, err
		}
	}
	shared, err := records.SharedArchiveTargets(ctx)
	if err != nil || shared[id] != 0 {
		return nil, nil, err
	}
	objects, err := row.StoredObjects()
	if err != nil {
		return nil, nil, err
	}
	if row.RetentionPlan == "" {
		return &row, &retentionPlan{TaskID: row.TaskID, NodeID: nodeID, Objects: objects, Commands: make(map[uint]uint)}, nil
	}
	var plan retentionPlan
	if err := json.Unmarshal([]byte(row.RetentionPlan), &plan); err != nil {
		return nil, nil, err
	}
	if plan.NodeID != nodeID || plan.TaskID != row.TaskID || !slices.Equal(plan.Objects, objects) || len(plan.Commands) == 0 {
		return nil, nil, nil
	}
	return &row, &plan, nil
}

// QueueRetention 保存命令和逐副本关联，避免部分入队或领取早于绑定。
// 若上一轮已收到全部成功回执但记录当时受保护，本轮只补做记录删除。
func (r *GormAgentCommandRepository) QueueRetention(ctx context.Context, old *model.BackupRecord, commands map[uint]*model.AgentCommand) (bool, error) {
	done := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, plan, err := retentionRecord(tx, old.ID, old.NodeID)
		if err != nil {
			return err
		}
		objects, err := old.StoredObjects()
		if err != nil || row == nil || row.TaskID != old.TaskID || !slices.Equal(objects, plan.Objects) || len(commands) == 0 {
			return errRetentionChanged
		}
		if (old.RetentionPlan != "" && row.RetentionPlan == "") || (row.RetentionPlan != "" && len(commands) != len(plan.Commands)) {
			return errRetentionChanged
		}
		if err := ensureNodeExists(tx, row.NodeID); err != nil {
			return err
		}
		allSucceeded := true
		for target, cmd := range commands {
			if cmd.NodeID != row.NodeID || cmd.RetentionRecordID != row.ID || cmd.Type != model.AgentCommandTypeDeleteStorageObject {
				return errRetentionChanged
			}
			if row.RetentionPlan != "" {
				id := plan.Commands[target]
				if id == 0 {
					return errRetentionChanged
				}
				var prior model.AgentCommand
				if err := tx.Select("status").Where("retention_record_id = ? AND node_id = ? AND type = ?", row.ID, row.NodeID, cmd.Type).First(&prior, id).Error; err != nil {
					return err
				}
				switch prior.Status {
				case model.AgentCommandStatusSucceeded:
					continue
				case model.AgentCommandStatusPending, model.AgentCommandStatusDispatched:
					allSucceeded = false
					continue
				case model.AgentCommandStatusFailed, model.AgentCommandStatusTimeout:
					// 用新编号替换失败的尝试，迟到的旧回执不能确认新命令。
				default:
					return errRetentionChanged
				}
			}
			if err := tx.Create(cmd).Error; err != nil {
				return err
			}
			plan.Commands[target] = cmd.ID
			allSucceeded = false
		}
		if allSucceeded {
			done = true
			return tx.Delete(&model.BackupRecord{}, row.ID).Error
		}
		data, err := json.Marshal(plan)
		if err != nil {
			return err
		}
		return tx.Model(row).UpdateColumn("retention_plan", string(data)).Error
	})
	return done && err == nil, err
}

func (p *retentionPlan) contains(commandID uint) bool {
	if p != nil {
		for _, id := range p.Commands {
			if id == commandID {
				return true
			}
		}
	}
	return false
}

// 与最后一条成功回执一起提交。写入失败时整笔回滚，原回执可以安全重试。
func finishRetention(tx *gorm.DB, cmd *model.AgentCommand) error {
	row, plan, err := retentionRecord(tx, cmd.RetentionRecordID, cmd.NodeID)
	if err != nil || !plan.contains(cmd.ID) {
		return err
	}
	ids := make([]uint, 0, len(plan.Commands))
	for _, id := range plan.Commands {
		ids = append(ids, id)
	}
	var n int64
	err = tx.Model(&model.AgentCommand{}).Where("id IN ? AND retention_record_id = ? AND node_id = ? AND type = ? AND status = ?",
		ids, row.ID, row.NodeID, model.AgentCommandTypeDeleteStorageObject, model.AgentCommandStatusSucceeded).Count(&n).Error
	if err != nil || n != int64(len(ids)) {
		return err
	}
	return tx.Delete(&model.BackupRecord{}, row.ID).Error
}
