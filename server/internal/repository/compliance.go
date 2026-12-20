package repository

import (
	"context"
	"time"
)

// ComplianceSnapshot 在同一读快照内返回周期统计及最新的成功备份和验证结果。
// 报表无需读取文件清单、日志、凭据及完整任务关联。
type ComplianceSnapshot struct {
	TaskID             uint       `json:"taskId"`
	TaskName           string     `json:"taskName"`
	Type               string     `json:"type"`
	Enabled            bool       `json:"enabled"`
	NodeID             uint       `json:"nodeId"`
	NodeName           string     `json:"nodeName"`
	NodePoolTag        string     `json:"nodePoolTag,omitempty"`
	CronExpr           string     `json:"cronExpr"`
	Encrypted          bool       `json:"encrypted"`
	RetentionDays      int        `json:"retentionDays"`
	SLAHoursRPO        int        `gorm:"column:sla_hours_rpo" json:"slaHoursRpo"`
	TotalRuns          int        `json:"totalRuns"`
	Successes          int        `json:"successes"`
	Failures           int        `json:"failures"`
	LastRecordID       uint       `json:"lastRecordId,omitempty"`
	LastStatus         string     `json:"lastStatus"`
	LastRunAt          *time.Time `json:"lastRunAt,omitempty"`
	LastSuccessID      uint       `json:"lastSuccessId,omitempty"`
	LastSuccessAt      *time.Time `json:"lastSuccessAt,omitempty"`
	ProtectedBytes     int64      `json:"protectedBytes"`
	VerificationID     uint       `json:"verificationId,omitempty"`
	VerificationMode   string     `json:"verificationMode,omitempty"`
	VerificationStatus string     `json:"verificationStatus,omitempty"`
	VerificationAt     *time.Time `json:"verificationAt,omitempty"`
}

func (r *GormBackupTaskRepository) ListComplianceSnapshots(ctx context.Context, since, now time.Time) ([]ComplianceSnapshot, error) {
	// 周期内的运行按开始时间统计。RPO 和保护量取最近一次成功完成的备份，
	// 验证证据只关联该备份，防止旧版本的验证通过被误认为是当前版本。
	const query = `
	WITH counts AS (
		SELECT task_id, COUNT(*) AS total_runs,
			SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END) AS successes,
			SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END) AS failures
		FROM backup_records WHERE started_at BETWEEN ? AND ? GROUP BY task_id
	)
	SELECT t.id AS task_id, t.name AS task_name, t.type, t.enabled, t.node_id, n.name AS node_name, t.node_pool_tag,
		t.cron_expr, t.encrypt AS encrypted, t.retention_days, t.sla_hours_rpo,
		c.total_runs, c.successes, c.failures, last.id AS last_record_id,
		COALESCE(last.status,'none') AS last_status, last.started_at AS last_run_at,
		ok.id AS last_success_id, ok.completed_at AS last_success_at, ok.started_at AS success_started,
		ok.file_size AS protected_bytes, v.id AS verification_id, v.mode AS verification_mode,
		v.status AS verification_status,v.started_at AS verification_at
	FROM backup_tasks t
	LEFT JOIN nodes n ON n.id = t.node_id
	LEFT JOIN counts c ON c.task_id=t.id
	LEFT JOIN backup_records last ON last.id=(
		SELECT id FROM backup_records WHERE task_id=t.id AND started_at<=?
		ORDER BY started_at DESC,id DESC LIMIT 1)
	LEFT JOIN backup_records ok ON ok.id=(
		SELECT id FROM backup_records WHERE task_id=t.id AND status='success' AND started_at<=?
		AND (completed_at IS NULL OR completed_at<=?)
		ORDER BY COALESCE(completed_at,started_at) DESC,id DESC LIMIT 1)
	LEFT JOIN verification_records v ON v.id=(
		SELECT id FROM verification_records WHERE backup_record_id=ok.id AND task_id=t.id AND started_at<=?
		ORDER BY started_at DESC,id DESC LIMIT 1)
	ORDER BY t.updated_at DESC,t.id DESC`
	// SQLite 表达式会丢失时间列的类型，因此旧数据缺失结束时间时在 Go 中回退。
	var rows []struct {
		ComplianceSnapshot
		SuccessStarted *time.Time
	}
	if err := r.db.WithContext(ctx).Raw(query, since, now, now, now, now, now).Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]ComplianceSnapshot, len(rows))
	for i, row := range rows {
		if row.LastSuccessAt == nil {
			row.LastSuccessAt = row.SuccessStarted
		}
		items[i] = row.ComplianceSnapshot
	}
	return items, nil
}
