package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

// 与需要及时清空的命令参数分开持久化。只有当前计划中的命令可确认对应副本。
type retentionPlan struct {
	TaskID, NodeID uint
	Objects        []model.BackupObject
	Commands       map[uint]uint   // 存储目标 -> 当前命令
	Versions       map[uint]string // 存储类型及加密配置的指纹
	PendingLocal   []uint
	Cancelable     bool // 仅首轮、全部为远端且尚未领取时可撤销
}

var errRetentionChanged = errors.New("backup retention eligibility or ownership changed")
var ErrRetentionInProgress = errors.New("backup retention in progress")

// 改名、收藏和连接测试不能改变归档的身份。配置版本号本身并不随每次编辑递增。
func RetentionTargetVersion(target *model.StorageTarget) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(target.Type+"\x00"+target.ConfigCiphertext)))
}

// 与领取共用 SQLite 写事务。任何副本已被领取、已重试或可能被本机删除时均拒绝加锁。
func cancelPendingRetention(tx *gorm.DB, row *model.BackupRecord) error {
	if row.Status != model.BackupRecordStatusDeleting {
		return ErrRetentionInProgress
	}
	// 撤销也会重新开放下载和恢复，不能把已更换配置的旧计划直接标为成功。
	_, plan, err := retentionRecord(tx, row.ID, row.NodeID)
	if err != nil {
		return err
	}
	if plan == nil || !plan.Cancelable || len(plan.PendingLocal) != 0 || len(plan.Commands) != len(plan.Objects) {
		return ErrRetentionInProgress
	}
	result := tx.Model(&model.AgentCommand{}).
		Where("retention_record_id = ? AND status = ? AND id IN ?", row.ID, model.AgentCommandStatusPending, slices.Collect(maps.Values(plan.Commands))).
		Updates(map[string]any{"status": model.AgentCommandStatusCanceled, "payload": "", "completed_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != int64(len(plan.Commands)) {
		return ErrRetentionInProgress
	}
	return tx.Model(row).UpdateColumns(map[string]any{"locked": true, "retention_plan": "", "status": model.BackupRecordStatusSuccess}).Error
}

// 领取可能晚于派发很久。在同一事务内复查保护条件和原始归属，避免把过期的
// 删除请求交给节点，或用旧回执删除已改变的记录。
func retentionRecord(tx *gorm.DB, id, nodeID uint) (*model.BackupRecord, *retentionPlan, error) {
	ctx := tx.Statement.Context
	records := NewBackupRecordRepository(tx)
	ok, err := records.canRemove(ctx, id, true)
	if err != nil || !ok {
		return nil, nil, err
	}
	var row model.BackupRecord
	if err := tx.Omit("Manifest", "LogContent").First(&row, id).Error; err != nil {
		return nil, nil, err
	}
	if nodeID == 0 || nodeID != row.NodeID || row.BackupKind == model.BackupKindRepository {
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
	versions := make(map[uint]string, len(objects))
	for _, obj := range objects {
		var target model.StorageTarget
		if err := tx.Select("id", "type", "config_ciphertext").First(&target, obj.StorageTargetID).Error; err != nil {
			return nil, nil, err
		}
		versions[target.ID] = RetentionTargetVersion(&target)
	}
	if row.RetentionPlan == "" {
		return &row, &retentionPlan{TaskID: row.TaskID, NodeID: nodeID, Objects: objects, Commands: make(map[uint]uint), Versions: versions}, nil
	}
	var plan retentionPlan
	if err := json.Unmarshal([]byte(row.RetentionPlan), &plan); err != nil {
		return nil, nil, err
	}
	if plan.NodeID != nodeID || plan.TaskID != row.TaskID || !slices.Equal(plan.Objects, objects) || len(plan.Commands) == 0 || !maps.Equal(versions, plan.Versions) {
		return nil, nil, nil
	}
	return &row, &plan, nil
}

// QueueRetention 保存命令和逐副本关联，避免部分入队或领取早于绑定。
// 若上一轮已收到全部成功回执但记录当时受保护，本轮只补做记录删除。
func (r *GormAgentCommandRepository) QueueRetention(ctx context.Context, old *model.BackupRecord, versions map[uint]string, commands map[uint]*model.AgentCommand) ([]uint, bool, error) {
	var local []uint
	done := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, plan, err := retentionRecord(tx, old.ID, old.NodeID)
		if err != nil {
			return err
		}
		objects, err := old.StoredObjects()
		if err != nil || row == nil || row.TaskID != old.TaskID || !slices.Equal(objects, plan.Objects) || len(commands) == 0 || !maps.Equal(versions, plan.Versions) {
			return errRetentionChanged
		}
		if row.Status != old.Status || (old.RetentionPlan != "" && row.RetentionPlan == "") || (row.RetentionPlan != "" && len(commands) != len(plan.Commands)) {
			return errRetentionChanged
		}
		if err := ensureNodeExists(tx, row.NodeID); err != nil {
			return err
		}
		if row.RetentionPlan == "" {
			for _, obj := range plan.Objects {
				if commands[obj.StorageTargetID] == nil {
					plan.PendingLocal = append(plan.PendingLocal, obj.StorageTargetID)
				}
			}
			// 手动清理也可包含失败备份的部分产物，不能通过撤销把它变成成功备份。
			plan.Cancelable = row.Status == model.BackupRecordStatusSuccess && len(plan.PendingLocal) == 0
		}
		local = plan.PendingLocal
		allSucceeded := len(local) == 0
		for target, cmd := range commands {
			if versions[target] == "" || cmd.NodeID != row.NodeID || cmd.RetentionRecordID != row.ID || cmd.Type != model.AgentCommandTypeDeleteStorageObject {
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
					plan.Cancelable = false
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
		return saveRetention(tx, row, plan)
	})
	return local, done && err == nil, err
}

func saveRetention(tx *gorm.DB, row *model.BackupRecord, plan *retentionPlan) error {
	data, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	result := tx.Model(row).UpdateColumns(map[string]any{"retention_plan": string(data), "status": model.BackupRecordStatusDeleting})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errRetentionChanged
	}
	return nil
}

// 删除本机副本也要等计划落库；磁盘操作不持有写事务。
func (r *GormAgentCommandRepository) ConfirmLocalRemoval(ctx context.Context, recordID, nodeID, targetID uint, version string) (bool, error) {
	var done bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row, plan, err := retentionRecord(tx, recordID, nodeID)
		if err != nil {
			return err
		}
		// 删除期间可能已续期。旧客户端的结果不能确认新版本，下一轮按同一路径幂等重试。
		if plan == nil || version == "" || plan.Versions[targetID] != version || !slices.Contains(plan.PendingLocal, targetID) {
			return errRetentionChanged
		}
		plan.PendingLocal = slices.DeleteFunc(plan.PendingLocal, func(id uint) bool { return id == targetID })
		done, err = finishCopies(tx, row, plan)
		if err != nil || done {
			return err
		}
		return saveRetention(tx, row, plan)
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
	_, err = finishCopies(tx, row, plan)
	return err
}

func finishCopies(tx *gorm.DB, row *model.BackupRecord, plan *retentionPlan) (bool, error) {
	if len(plan.PendingLocal) > 0 {
		return false, nil
	}
	ids := slices.Collect(maps.Values(plan.Commands))
	var n int64
	err := tx.Model(&model.AgentCommand{}).Where("id IN ? AND retention_record_id = ? AND node_id = ? AND type = ? AND status = ?",
		ids, row.ID, row.NodeID, model.AgentCommandTypeDeleteStorageObject, model.AgentCommandStatusSucceeded).Count(&n).Error
	if err != nil || n != int64(len(ids)) {
		return false, err
	}
	return true, tx.Delete(&model.BackupRecord{}, row.ID).Error
}
