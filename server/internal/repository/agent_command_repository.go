package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

// AgentCommandRepository 维护 Agent 命令队列。
type AgentCommandRepository interface {
	Create(ctx context.Context, cmd *model.AgentCommand) error
	QueueRetention(ctx context.Context, old *model.BackupRecord, versions map[uint]string, commands map[uint]*model.AgentCommand) ([]uint, bool, error)
	ConfirmLocalRemoval(ctx context.Context, recordID, nodeID, targetID uint, version string) (bool, error)
	FindByID(ctx context.Context, id uint) (*model.AgentCommand, error)
	// ClaimPending 以原子方式把该节点一条 pending 命令置为 dispatched，
	// 并返回领取到的命令。无命令时返回 (nil, nil)。
	ClaimPending(ctx context.Context, nodeID uint) (*model.AgentCommand, error)
	Update(ctx context.Context, cmd *model.AgentCommand) error
	// CompleteDispatched 只在命令仍处于 dispatched 时写入终态。
	// 返回 false 表示命令已被超时监控或其它流程终结，调用方不应覆盖。
	CompleteDispatched(ctx context.Context, cmd *model.AgentCommand) (bool, error)
	// MarkStaleTimeout 把 dispatched 状态但超时未完成的命令标记为 timeout。
	// 返回被标记的行数。不返回具体命令（供背景监控简单调用）。
	MarkStaleTimeout(ctx context.Context, threshold time.Time) (int64, error)
	// TimeoutActive 原子核对扫描时的状态、领取时间及长任务的续租信号。
	TimeoutActive(ctx context.Context, cmd *model.AgentCommand, threshold time.Time) (bool, error)
	FinishTimeout(ctx context.Context, id uint) error
	// EndRead 结束等待中的目录浏览、数据库发现，忽略已结束的请求和后台作业。
	EndRead(ctx context.Context, id uint, timedOut bool) error
	// ListStaleDispatched 列出 dispatched 但已超时、尚未被标记的命令。
	// 调用方需要把它们逐一标记 timeout 并联动关联记录状态。
	ListStaleDispatched(ctx context.Context, threshold time.Time) ([]model.AgentCommand, error)
	// ListStaleActive 列出待超时的命令及上次超时后仍需更新关联记录的命令。
	// pending 使用 created_at 判定，dispatched 使用 dispatched_at 判定。
	ListStaleActive(ctx context.Context, threshold time.Time) ([]model.AgentCommand, error)
	// ListPendingByNode 列出某节点下的所有 pending/dispatched 命令。
	// 用于删除节点或节点离线时的清理。
	ListPendingByNode(ctx context.Context, nodeID uint) ([]model.AgentCommand, error)
	NodeQueueSummaries(ctx context.Context) (map[uint]AgentCommandQueueSummary, error)
}

type AgentCommandQueueSummary struct {
	NodeID         uint       `json:"nodeId"`
	Pending        int        `json:"pending"`
	Dispatched     int        `json:"dispatched"`
	Running        int        `json:"running"`
	Depth          int        `json:"depth"`
	Timeouts       int        `json:"timeouts"`
	RecentFailures int        `json:"recentFailures"`
	LastError      string     `json:"lastError,omitempty"`
	OldestActiveAt *time.Time `json:"oldestActiveAt,omitempty"`
}

type agentCommandTerminalCounts struct {
	NodeID         uint
	Timeouts       int
	RecentFailures int
}

type agentCommandLastError struct {
	NodeID       uint
	ErrorMessage string
}

type GormAgentCommandRepository struct {
	db *gorm.DB
}

func NewAgentCommandRepository(db *gorm.DB) *GormAgentCommandRepository {
	return &GormAgentCommandRepository{db: db}
}

func (r *GormAgentCommandRepository) Create(ctx context.Context, cmd *model.AgentCommand) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(cmd).Error; err != nil {
			return err
		}
		// 节点可能在请求读取配置之后被移除，不能留下永远无人领取的命令。
		return ensureNodeExists(tx, cmd.NodeID)
	})
}

func (r *GormAgentCommandRepository) FindByID(ctx context.Context, id uint) (*model.AgentCommand, error) {
	var item model.AgentCommand
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// ClaimPending 在事务中领取一条命令。私密参数只随本次结果返回，领取后立即清空。
// 空轮询只读。事务从条件写入开始，避免与保留锁并发时 SQLite 读锁升级失败。
func (r *GormAgentCommandRepository) ClaimPending(ctx context.Context, nodeID uint) (*model.AgentCommand, error) {
	var id uint
	db := r.db.WithContext(ctx)
	if err := db.Model(&model.AgentCommand{}).Where("node_id = ? AND status = ?", nodeID, model.AgentCommandStatusPending).
		Order("id asc").Limit(1).Pluck("id", &id).Error; err != nil || id == 0 {
		return nil, err
	}
	var claimed *model.AgentCommand
	err := db.Transaction(func(tx *gorm.DB) error {
		var item model.AgentCommand
		now := time.Now().UTC()
		err := tx.Raw(`UPDATE agent_commands SET status = ?, dispatched_at = ?, updated_at = ?
			WHERE id = ? AND node_id = ? AND status = ? RETURNING *`,
			model.AgentCommandStatusDispatched, now, now, id, nodeID, model.AgentCommandStatusPending).Scan(&item).Error
		if err != nil || item.ID == 0 {
			// 已被撤销、超时或由其他轮询领取。
			return err
		}
		if item.RetentionRecordID != 0 {
			_, plan, err := retentionRecord(tx, item.RetentionRecordID, nodeID)
			if err != nil {
				return err
			}
			if !plan.contains(item.ID) {
				return tx.Model(&item).
					Updates(map[string]any{"status": model.AgentCommandStatusFailed, "payload": "", "dispatched_at": nil,
						"completed_at": now, "error_message": errRetentionChanged.Error()}).Error
			}
		}
		if item.HasPrivatePayload() {
			if err := tx.Model(&model.AgentCommand{}).Where("id = ?", item.ID).UpdateColumn("payload", "").Error; err != nil {
				return err
			}
		}
		claimed = &item
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (r *GormAgentCommandRepository) Update(ctx context.Context, cmd *model.AgentCommand) error {
	return r.db.WithContext(ctx).Save(cmd).Error
}

// 旧版 Master 已下发的命令可能尚未清理参数。根据库中类型判断，保留备份和恢复的关联编号。
func terminalCommandPayload() any {
	return gorm.Expr("CASE WHEN type IN ? THEN '' ELSE payload END", model.PrivateAgentCommandTypes())
}

func (r *GormAgentCommandRepository) CompleteDispatched(ctx context.Context, cmd *model.AgentCommand) (bool, error) {
	db := r.db.WithContext(ctx)
	if cmd.Type != model.AgentCommandTypeDeleteStorageObject || cmd.RetentionRecordID == 0 || cmd.Status != model.AgentCommandStatusSucceeded {
		return completeDispatched(db, cmd)
	}
	var completed bool
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		completed, err = completeDispatched(tx, cmd)
		if err != nil || !completed {
			return err
		}
		return finishRetention(tx, cmd)
	})
	return completed && err == nil, err
}

func completeDispatched(db *gorm.DB, cmd *model.AgentCommand) (bool, error) {
	result := db.Model(&model.AgentCommand{}).
		Where("id = ? AND node_id = ? AND status = ?", cmd.ID, cmd.NodeID, model.AgentCommandStatusDispatched).
		Updates(map[string]any{
			"status":        cmd.Status,
			"error_message": cmd.ErrorMessage,
			"result":        cmd.Result,
			"payload":       terminalCommandPayload(),
			"completed_at":  cmd.CompletedAt,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

func (r *GormAgentCommandRepository) MarkStaleTimeout(ctx context.Context, threshold time.Time) (int64, error) {
	result := r.db.WithContext(ctx).Model(&model.AgentCommand{}).
		Where("status = ? AND dispatched_at < ?", model.AgentCommandStatusDispatched, threshold).
		Updates(map[string]any{
			"status":          model.AgentCommandStatusTimeout,
			"error_message":   "agent did not report result before timeout",
			"completed_at":    time.Now().UTC(),
			"timeout_pending": linkedTimeout(),
			"payload":         terminalCommandPayload(),
		})
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

func linkedTimeout() any {
	return gorm.Expr("type IN ?", []string{model.AgentCommandTypeRunTask, model.AgentCommandTypeRestoreRecord})
}

func (r *GormAgentCommandRepository) FinishTimeout(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Model(&model.AgentCommand{}).
		Where("id = ? AND status = ? AND timeout_pending = ?", id, model.AgentCommandStatusTimeout, true).
		UpdateColumn("timeout_pending", false).Error
}

func (r *GormAgentCommandRepository) TimeoutActive(ctx context.Context, cmd *model.AgentCommand, threshold time.Time) (bool, error) {
	if cmd.Status != model.AgentCommandStatusPending && cmd.Status != model.AgentCommandStatusDispatched {
		return false, nil
	}
	changes := map[string]any{
		"status":        model.AgentCommandStatusTimeout,
		"error_message": cmd.ErrorMessage,
		"completed_at":  cmd.CompletedAt,
	}
	changes["payload"] = terminalCommandPayload()
	changes["timeout_pending"] = linkedTimeout()
	db := r.db.WithContext(ctx)
	query := db.Model(&model.AgentCommand{}).
		Where("id = ? AND status = ?", cmd.ID, cmd.Status).
		Where(map[string]any{"dispatched_at": cmd.DispatchedAt})
	// 在同一条 UPDATE 内检查续租，避免扫描后刚收到的心跳或进度被忽略。
	// 短命令或尚未领取的命令不能靠节点心跳续租。
	if cmd.Status == model.AgentCommandStatusDispatched && (cmd.Type == model.AgentCommandTypeRunTask || cmd.Type == model.AgentCommandTypeRestoreRecord) {
		var link struct {
			RecordID  uint `json:"recordId"`
			RestoreID uint `json:"restoreRecordId"`
		}
		if json.Unmarshal([]byte(cmd.Payload), &link) == nil {
			var active *gorm.DB
			switch {
			case cmd.Type == model.AgentCommandTypeRunTask && link.RecordID != 0:
				active = db.Model(&model.BackupRecord{}).Where("id = ? AND status = ?", link.RecordID, model.BackupRecordStatusRunning)
			case cmd.Type == model.AgentCommandTypeRestoreRecord && link.RestoreID != 0:
				active = db.Model(&model.RestoreRecord{}).Where("id = ? AND status = ?", link.RestoreID, model.RestoreRecordStatusRunning)
			}
			if active != nil {
				heartbeat := db.Model(&model.Node{}).Select("1").Where("id = ? AND status = ? AND last_seen > ?", cmd.NodeID, model.NodeStatusOnline, threshold)
				active = active.Select("1").Where("(updated_at > ? OR EXISTS (?))", threshold, heartbeat)
				query = query.Where("NOT EXISTS (?)", active)
			}
		}
	}
	result := query.Updates(changes)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

func (r *GormAgentCommandRepository) EndRead(ctx context.Context, id uint, timedOut bool) error {
	status, message := model.AgentCommandStatusCanceled, ""
	if timedOut {
		status, message = model.AgentCommandStatusTimeout, "等待 Agent 响应超时"
	}
	return r.db.WithContext(ctx).Model(&model.AgentCommand{}).
		Where("id = ? AND type IN ? AND status IN ?", id,
			[]string{model.AgentCommandTypeDiscoverDB, model.AgentCommandTypeListDir},
			[]string{model.AgentCommandStatusPending, model.AgentCommandStatusDispatched}).
		Updates(map[string]any{
			"status": status, "error_message": message, "completed_at": time.Now().UTC(), "payload": "",
		}).Error
}

// ListStaleDispatched 列出 dispatched 但 dispatched_at 早于 threshold 的命令。
func (r *GormAgentCommandRepository) ListStaleDispatched(ctx context.Context, threshold time.Time) ([]model.AgentCommand, error) {
	var items []model.AgentCommand
	if err := r.db.WithContext(ctx).
		Where("status = ? AND dispatched_at < ?", model.AgentCommandStatusDispatched, threshold).
		Order("id asc").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormAgentCommandRepository) ListStaleActive(ctx context.Context, threshold time.Time) ([]model.AgentCommand, error) {
	var items []model.AgentCommand
	if err := r.db.WithContext(ctx).
		Where(
			"(status = ? AND created_at < ?) OR (status = ? AND dispatched_at < ?) OR (status = ? AND timeout_pending = ?)",
			model.AgentCommandStatusPending, threshold,
			model.AgentCommandStatusDispatched, threshold,
			model.AgentCommandStatusTimeout, true,
		).
		Order("id asc").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListPendingByNode 列出某节点下所有待执行（pending 或 dispatched）命令。
func (r *GormAgentCommandRepository) ListPendingByNode(ctx context.Context, nodeID uint) ([]model.AgentCommand, error) {
	var items []model.AgentCommand
	if err := r.db.WithContext(ctx).
		Where("node_id = ? AND status IN ?", nodeID, []string{
			model.AgentCommandStatusPending,
			model.AgentCommandStatusDispatched,
		}).
		Order("id asc").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormAgentCommandRepository) NodeQueueSummaries(ctx context.Context) (map[uint]AgentCommandQueueSummary, error) {
	summaries, err := r.activeQueueSummaries(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.applyTerminalQueueStats(ctx, summaries); err != nil {
		return nil, err
	}
	return summaries, nil
}

func (r *GormAgentCommandRepository) activeQueueSummaries(ctx context.Context) (map[uint]AgentCommandQueueSummary, error) {
	var items []model.AgentCommand
	if err := r.db.WithContext(ctx).
		Select("node_id", "type", "status", "created_at", "dispatched_at").
		Where("status IN ?", []string{
			model.AgentCommandStatusPending,
			model.AgentCommandStatusDispatched,
		}).
		Order("node_id asc, id asc").
		Find(&items).Error; err != nil {
		return nil, err
	}
	summaries := make(map[uint]AgentCommandQueueSummary)
	for i := range items {
		cmd := &items[i]
		summary := summaries[cmd.NodeID]
		summary.NodeID = cmd.NodeID
		switch cmd.Status {
		case model.AgentCommandStatusPending:
			summary.Pending++
			summary.Depth++
			summary.OldestActiveAt = oldestTime(summary.OldestActiveAt, &cmd.CreatedAt)
		case model.AgentCommandStatusDispatched:
			summary.Dispatched++
			summary.Depth++
			if isLongRunningAgentCommand(cmd.Type) {
				summary.Running++
			}
			summary.OldestActiveAt = oldestTime(summary.OldestActiveAt, cmd.DispatchedAt)
		}
		summaries[cmd.NodeID] = summary
	}
	return summaries, nil
}

func (r *GormAgentCommandRepository) applyTerminalQueueStats(ctx context.Context, summaries map[uint]AgentCommandQueueSummary) error {
	// 保留监控使用的累计超时数，节点健康只依据近 24 小时内的失败或超时。
	var counts []agentCommandTerminalCounts
	terminalStatuses := []string{
		model.AgentCommandStatusFailed,
		model.AgentCommandStatusTimeout,
	}
	since := time.Now().UTC().Add(-24 * time.Hour)
	if err := r.db.WithContext(ctx).
		Model(&model.AgentCommand{}).
		Select(`node_id,
			SUM(CASE WHEN status = ? THEN 1 ELSE 0 END) AS timeouts,
			SUM(CASE WHEN julianday(COALESCE(completed_at, updated_at, created_at)) >= julianday(?) THEN 1 ELSE 0 END) AS recent_failures`,
			model.AgentCommandStatusTimeout, since).
		Where("status IN ?", terminalStatuses).
		Group("node_id").
		Scan(&counts).Error; err != nil {
		return err
	}
	for _, item := range counts {
		summary := summaries[item.NodeID]
		summary.NodeID = item.NodeID
		summary.Timeouts = item.Timeouts
		summary.RecentFailures = item.RecentFailures
		summaries[item.NodeID] = summary
	}

	latestByNode := r.db.WithContext(ctx).
		Model(&model.AgentCommand{}).
		Select("node_id, MAX(COALESCE(completed_at, updated_at, created_at)) AS last_error_at").
		Where("status IN ? AND error_message <> ''", terminalStatuses).
		Group("node_id")

	var lastErrors []agentCommandLastError
	if err := r.db.WithContext(ctx).
		Table("agent_commands AS cmd").
		Select("cmd.node_id, cmd.error_message").
		Joins("JOIN (?) latest ON latest.node_id = cmd.node_id AND latest.last_error_at = COALESCE(cmd.completed_at, cmd.updated_at, cmd.created_at)", latestByNode).
		Where("cmd.status IN ? AND cmd.error_message <> ''", terminalStatuses).
		Order("cmd.node_id asc, cmd.id desc").
		Scan(&lastErrors).Error; err != nil {
		return err
	}
	seenLastError := make(map[uint]struct{}, len(lastErrors))
	for _, item := range lastErrors {
		if _, ok := seenLastError[item.NodeID]; ok {
			continue
		}
		summary := summaries[item.NodeID]
		summary.NodeID = item.NodeID
		summary.LastError = item.ErrorMessage
		summaries[item.NodeID] = summary
		seenLastError[item.NodeID] = struct{}{}
	}
	return nil
}

func oldestTime(current *time.Time, candidate *time.Time) *time.Time {
	if candidate == nil {
		return current
	}
	if current == nil || candidate.Before(*current) {
		value := *candidate
		return &value
	}
	return current
}

func isLongRunningAgentCommand(commandType string) bool {
	return commandType == model.AgentCommandTypeRunTask || commandType == model.AgentCommandTypeRestoreRecord
}
