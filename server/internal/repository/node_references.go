package repository

import (
	"context"
	"errors"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

var ErrNodeMissing = errors.New("execution node no longer exists")

// 在写事务取得锁后校验目标，关闭配置校验、节点池选择与实际写入之间的删除窗口。
func ensureNodeExists(tx *gorm.DB, id uint) error {
	if id == 0 {
		return nil // Master
	}
	var count int64
	if err := tx.Model(&model.Node{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return ErrNodeMissing
	}
	return nil
}

// NodeReferences 记录执行节点的实时依赖。任务迁移和节点池重新调度都不会改变历史归档的执行节点。
type NodeReferences struct {
	ID           uint   `json:"id"`
	Name         string `json:"name"`
	IsLocal      bool   `json:"isLocal"`
	CanDelete    bool   `json:"canDelete"`
	TaskCount    int64  `json:"taskCount"`
	BackupCount  int64  `json:"backupCount"`
	RunningCount int64  `json:"runningCount"`
	RestoreCount int64  `json:"restoreCount"`
	CommandCount int64  `json:"commandCount"`
}

const nodeRemovable = "task_count + backup_count + running_count + restore_count + command_count = 0"

const nodeReferenceCounts = `SELECT
	(SELECT count(*) FROM backup_tasks WHERE node_id = @node) AS task_count,
	(SELECT count(*) FROM backup_records WHERE node_id = @node AND status IN ('success','deleting')) AS backup_count,
	(SELECT count(*) FROM backup_records WHERE node_id = @node AND status = 'running') AS running_count,
	(SELECT count(*) FROM restore_records WHERE node_id = @node AND status = 'running') AS restore_count,
	(SELECT count(*) FROM agent_commands WHERE node_id = @node AND status IN ('pending','dispatched')) AS command_count`

func (r *GormNodeRepository) References(ctx context.Context, id uint) (*NodeReferences, error) {
	var refs NodeReferences
	err := r.db.WithContext(ctx).Raw(`SELECT n.id, n.name, n.is_local, refs.*,
		(n.is_local = 0 AND `+nodeRemovable+`) AS can_delete
		FROM nodes n CROSS JOIN (`+nodeReferenceCounts+`) AS refs WHERE n.id = @node`,
		map[string]any{"node": id}).Scan(&refs).Error
	if err != nil || refs.ID == 0 {
		return nil, err
	}
	return &refs, nil
}

// 心跳更新不应中断删除。名称、节点类型与所有引用条件在同一条 DELETE 中复核。
func (r *GormNodeRepository) DeleteIfUnused(ctx context.Context, id uint, name string) (bool, error) {
	result := r.db.WithContext(ctx).Exec(`DELETE FROM nodes WHERE id = @node AND name = @name AND is_local = 0
		AND (SELECT `+nodeRemovable+` FROM (`+nodeReferenceCounts+`))`,
		map[string]any{"node": id, "name": name})
	return result.RowsAffected == 1, result.Error
}
