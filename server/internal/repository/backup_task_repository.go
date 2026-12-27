package repository

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type BackupTaskListOptions struct {
	Type             string
	Enabled          *bool
	SearchOnly       bool
	DependenciesOnly bool
}

type TaskRemovalStats struct {
	TaskID       uint  `json:"-"`
	LatestID     uint  `json:"-"`
	RecordCount  int   `json:"recordCount"`
	LockedCount  int   `json:"lockedCount"`
	RunningCount int   `json:"runningCount"`
	SharedCount  int   `json:"sharedCount"`
	TotalSize    int64 `json:"totalSize"`
}

type TaskSLASnapshot struct {
	ID            uint
	Name          string
	NodeID        uint
	NodeName      string
	SLAHoursRPO   int `gorm:"column:sla_hours_rpo"`
	CreatedAt     time.Time
	LastSuccessAt *time.Time
}

// CalendarTask 只包含计划日历所需的任务和节点摘要。
type CalendarTask struct {
	ID                 uint      `json:"id"`
	Name               string    `json:"name"`
	Type               string    `json:"type"`
	Enabled            bool      `json:"enabled"`
	CronExpr           string    `json:"cronExpr"`
	VerifyEnabled      bool      `json:"verifyEnabled"`
	VerifyCronExpr     string    `json:"verifyCronExpr"`
	VerifyMode         string    `json:"verifyMode"`
	MaintenanceWindows string    `json:"maintenanceWindows"`
	NodeID             uint      `json:"nodeId"`
	NodeName           string    `json:"nodeName,omitempty"`
	NodeLocal          bool      `json:"nodeLocal,omitempty"`
	NodePoolTag        string    `json:"nodePoolTag,omitempty"`
	Tags               string    `json:"tags"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// RPOStatus 返回距上次成功的小时数及是否超时。新任务的首次保护期限从创建时起算。
func (s TaskSLASnapshot) RPOStatus(now time.Time) (hours float64, overdue bool) {
	start := s.CreatedAt
	if s.LastSuccessAt != nil {
		start = *s.LastSuccessAt
	}
	hours = max(0, now.Sub(start).Hours())
	return hours, s.SLAHoursRPO > 0 && hours > float64(s.SLAHoursRPO)
}

type BackupTaskRepository interface {
	TryUse(uint) func()
	TryRemove(uint) func()
	List(context.Context, BackupTaskListOptions) ([]model.BackupTask, error)
	RemovalStats(context.Context, []uint) (map[uint]TaskRemovalStats, error)
	ListSLASnapshots(context.Context) ([]TaskSLASnapshot, error)
	ListCalendarTasks(context.Context, uint) ([]CalendarTask, error)
	FindTaskSchedule(context.Context, uint, string) (*model.BackupTask, error)
	UpdateTaskSchedule(context.Context, *model.BackupTask, string, string) (bool, error)
	FindByID(context.Context, uint) (*model.BackupTask, error)
	FindByName(context.Context, string) (*model.BackupTask, error)
	ListSchedulable(context.Context) ([]model.BackupTask, error)
	ListVerifySchedulable(context.Context) ([]model.BackupTask, error)
	Count(context.Context) (int64, error)
	CountEnabled(context.Context) (int64, error)
	CountByStorageTargetID(context.Context, uint) (int64, error)
	FixedNodeTaskCounts(context.Context) (map[uint]int64, error)
	ListByNodeID(context.Context, uint) ([]model.BackupTask, error)
	DistinctTags(context.Context) ([]string, error)
	Create(context.Context, *model.BackupTask) error
	Update(context.Context, *model.BackupTask) error
	UpdateIfCurrent(context.Context, *model.BackupTask, *time.Time) error
	UpdateRunStatus(context.Context, *model.BackupRecord) error
	SetEnabled(context.Context, uint, time.Time, bool) (bool, error)
	Delete(context.Context, uint) error
}

type GormBackupTaskRepository struct {
	db *gorm.DB
	recordAccess
}

func NewBackupTaskRepository(db *gorm.DB) *GormBackupTaskRepository {
	return &GormBackupTaskRepository{db: db}
}

// ListCalendarTasks 包含停用和仅手动的任务；不加载源配置、存储关联或节点凭据。
func (r *GormBackupTaskRepository) ListCalendarTasks(ctx context.Context, taskID uint) ([]CalendarTask, error) {
	query := r.db.WithContext(ctx).Table("backup_tasks AS t").
		Select(`t.id, t.name, t.type, t.enabled, t.cron_expr, t.verify_enabled, t.verify_cron_expr,
			t.verify_mode, t.maintenance_windows, t.node_id, n.name AS node_name,
			n.is_local AS node_local, t.node_pool_tag, t.tags, t.updated_at`).
		Joins("LEFT JOIN nodes AS n ON n.id = t.node_id")
	if taskID != 0 {
		query = query.Where("t.id = ?", taskID)
	}
	items := []CalendarTask{}
	if err := query.Order("t.id asc").Scan(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// FindTaskSchedule 只取指定调度回调和校验需要的字段。验证仅对 MySQL 检查 PITR。
func (r *GormBackupTaskRepository) FindTaskSchedule(ctx context.Context, id uint, kind string) (*model.BackupTask, error) {
	columns := "id, name, enabled, updated_at, "
	switch kind {
	case "backup":
		columns += "cron_expr, node_id, maintenance_windows"
	case "verify":
		columns += `type, verify_enabled, verify_cron_expr, verify_mode,
			CASE WHEN lower(trim(type)) = 'mysql' THEN extra_config END AS extra_config`
	default:
		return nil, errors.New("invalid task schedule kind")
	}
	var item model.BackupTask
	if err := r.db.WithContext(ctx).Select(columns).First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// UpdateTaskSchedule 同时核对任务版本、启用状态和原表达式，只写目标规则与新版本。
func (r *GormBackupTaskRepository) UpdateTaskSchedule(ctx context.Context, original *model.BackupTask, kind, expr string) (bool, error) {
	query := r.db.WithContext(ctx).Model(&model.BackupTask{}).
		Where("id = ? AND updated_at = ? AND enabled = ?", original.ID, original.UpdatedAt, true)
	var column string
	switch kind {
	case "backup":
		column = "cron_expr"
		query = query.Where("cron_expr = ?", original.CronExpr)
	case "verify":
		column = "verify_cron_expr"
		query = query.Where("verify_enabled = ? AND verify_cron_expr = ?", true, original.VerifyCronExpr)
	default:
		return false, errors.New("invalid task schedule kind")
	}
	revision := time.Now()
	if !revision.After(original.UpdatedAt) {
		revision = original.UpdatedAt.Add(time.Nanosecond)
	}
	result := query.UpdateColumns(map[string]any{column: expr, "updated_at": revision})
	return result.RowsAffected == 1, result.Error
}

// ListSLASnapshots 一次查询启用 RPO 的任务及最近一次成功完成时间。
// 保留没有成功记录的任务，不读取备份日志、文件清单或存储配置。
func (r *GormBackupTaskRepository) ListSLASnapshots(ctx context.Context) ([]TaskSLASnapshot, error) {
	var items []TaskSLASnapshot
	const query = `
		SELECT t.id, t.name, t.node_id, n.name AS node_name, t.sla_hours_rpo, t.created_at,
		       last.completed_at AS last_success_at
		FROM backup_tasks AS t
		LEFT JOIN nodes AS n ON n.id = t.node_id
		LEFT JOIN backup_records AS last ON last.id = (
			SELECT id FROM backup_records
			WHERE task_id = t.id AND status = ? AND completed_at IS NOT NULL
			ORDER BY completed_at DESC, id DESC LIMIT 1
		)
		WHERE t.enabled = ? AND t.sla_hours_rpo > 0
		ORDER BY t.updated_at DESC, t.id DESC`
	if err := r.db.WithContext(ctx).Raw(query, model.BackupRecordStatusSuccess, true).Scan(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormBackupTaskRepository) List(ctx context.Context, options BackupTaskListOptions) ([]model.BackupTask, error) {
	query := r.db.WithContext(ctx).Model(&model.BackupTask{}).Order("updated_at desc, id desc")
	if options.DependenciesOnly {
		query = query.Select("id", "name", "enabled", "depends_on_task_ids", "updated_at")
	} else if options.SearchOnly {
		query = query.Select("id", "name", "type", "tags", "source_path", "db_host", "db_name", "node_pool_tag")
	} else {
		query = query.Preload("StorageTarget").Preload("StorageTargets").Preload("Node")
	}
	if options.Type != "" {
		query = query.Where("type = ?", options.Type)
	}
	if options.Enabled != nil {
		query = query.Where("enabled = ?", *options.Enabled)
	}
	var items []model.BackupTask
	if err := query.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormBackupTaskRepository) FindByID(ctx context.Context, id uint) (*model.BackupTask, error) {
	var item model.BackupTask
	if err := r.db.WithContext(ctx).Preload("StorageTarget").Preload("StorageTargets").Preload("Node").First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormBackupTaskRepository) FindByName(ctx context.Context, name string) (*model.BackupTask, error) {
	var item model.BackupTask
	if err := r.db.WithContext(ctx).Where("name = ?", name).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormBackupTaskRepository) ListSchedulable(ctx context.Context) ([]model.BackupTask, error) {
	var items []model.BackupTask
	if err := r.db.WithContext(ctx).Preload("StorageTarget").Preload("StorageTargets").Preload("Node").Where("enabled = ? AND cron_expr <> ''", true).Order("id asc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListVerifySchedulable 列出所有启用且配置了验证 cron 的任务。
// 与 ListSchedulable 的区别：即使任务本身没有备份 cron，只要配置了 verify_cron_expr
// 也会被调度（验证是独立的定时动作）。
func (r *GormBackupTaskRepository) ListVerifySchedulable(ctx context.Context) ([]model.BackupTask, error) {
	var items []model.BackupTask
	if err := r.db.WithContext(ctx).
		Preload("StorageTarget").
		Preload("StorageTargets").
		Preload("Node").
		Where("enabled = ? AND verify_enabled = ? AND verify_cron_expr <> ''", true, true).
		Order("id asc").
		Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// DistinctTags 返回系统中所有任务使用过的唯一标签（用于 UI 建议）。
// tags 字段是逗号分隔字符串，此方法会扁平化后去重。
func (r *GormBackupTaskRepository) DistinctTags(ctx context.Context) ([]string, error) {
	var rows []struct {
		Tags string
	}
	if err := r.db.WithContext(ctx).
		Model(&model.BackupTask{}).
		Select("tags").
		Where("tags <> ''").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	result := []string{}
	for _, row := range rows {
		for _, raw := range splitTags(row.Tags) {
			if !seen[raw] {
				seen[raw] = true
				result = append(result, raw)
			}
		}
	}
	return result, nil
}

// splitTags 把逗号分隔的 tags 字符串拆成 trim 后的非空切片。
func splitTags(value string) []string {
	if value == "" {
		return nil
	}
	var out []string
	for _, t := range splitAndTrim(value, ",") {
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// splitAndTrim 内部工具函数：按分隔符切分并去除每段空白。
func splitAndTrim(value, sep string) []string {
	parts := make([]string, 0)
	for _, p := range bytesSplit(value, sep) {
		trimmed := bytesTrimSpace(p)
		parts = append(parts, trimmed)
	}
	return parts
}

// bytesSplit / bytesTrimSpace 只是 strings 的薄包装，便于此仓储文件不引入 strings 依赖。
func bytesSplit(value, sep string) []string {
	out := []string{}
	start := 0
	for i := 0; i+len(sep) <= len(value); i++ {
		if value[i:i+len(sep)] == sep {
			out = append(out, value[start:i])
			start = i + len(sep)
			i += len(sep) - 1
		}
	}
	out = append(out, value[start:])
	return out
}

func bytesTrimSpace(value string) string {
	start, end := 0, len(value)
	for start < end && (value[start] == ' ' || value[start] == '\t' || value[start] == '\n' || value[start] == '\r') {
		start++
	}
	for end > start && (value[end-1] == ' ' || value[end-1] == '\t' || value[end-1] == '\n' || value[end-1] == '\r') {
		end--
	}
	return value[start:end]
}

func (r *GormBackupTaskRepository) Count(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.BackupTask{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *GormBackupTaskRepository) CountEnabled(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.BackupTask{}).Where("enabled = ?", true).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *GormBackupTaskRepository) CountByStorageTargetID(ctx context.Context, storageTargetID uint) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Raw("SELECT count(*) FROM backup_tasks WHERE "+storageTaskReferences, storageReferenceArgs(storageTargetID)).Scan(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// FixedNodeTaskCounts 排除动态节点池，未指定节点的本机任务统一计入 0。
func (r *GormBackupTaskRepository) FixedNodeTaskCounts(ctx context.Context) (map[uint]int64, error) {
	var rows []struct {
		NodeID uint
		Total  int64
	}
	if err := r.db.WithContext(ctx).Model(&model.BackupTask{}).
		Select("COALESCE(node_id, 0) AS node_id, COUNT(*) AS total").
		Where("COALESCE(TRIM(node_pool_tag), '') = ''").
		Group("COALESCE(node_id, 0)").Scan(&rows).Error; err != nil {
		return nil, err
	}
	counts := make(map[uint]int64, len(rows))
	for _, row := range rows {
		counts[row.NodeID] = row.Total
	}
	return counts, nil
}

// ListByNodeID 列出绑定到指定节点的任务。用于 Agent 拉取本节点待执行任务。
func (r *GormBackupTaskRepository) ListByNodeID(ctx context.Context, nodeID uint) ([]model.BackupTask, error) {
	var items []model.BackupTask
	query := r.db.WithContext(ctx).Preload("StorageTarget").Preload("StorageTargets").Preload("Node")
	if nodeID == 0 {
		query = query.Where("node_id = 0 OR node_id IS NULL")
	} else {
		query = query.Where("node_id = ?", nodeID)
	}
	if err := query.Order("id asc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormBackupTaskRepository) Create(ctx context.Context, item *model.BackupTask) error {
	enabled, days, copies := item.Enabled, item.RetentionDays, item.MaxBackups
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("StorageTarget", "StorageTargets", "Node").Create(item).Error; err != nil {
			return err
		}
		if err := checkTaskTargets(tx, item); err != nil {
			return err
		}
		// GORM 的字段默认值会覆盖 false 和 0。提交前恢复用户明确选择的停用和不限期策略。
		if item.Enabled != enabled || item.RetentionDays != days || item.MaxBackups != copies {
			if err := tx.Model(&model.BackupTask{}).Where("id = ?", item.ID).UpdateColumns(map[string]any{
				"enabled": enabled, "retention_days": days, "max_backups": copies,
			}).Error; err != nil {
				return err
			}
			item.Enabled, item.RetentionDays, item.MaxBackups = enabled, days, copies
		}
		return NewBackupTaskRepository(tx).syncStorageTargets(ctx, item)
	})
}

// UpdateRunStatus 只更新运行摘要。节点池选出的临时节点与旧任务配置不能写回任务。
// 同一任务已有后续运行时，迟到的回执仅更新对应记录。
func (r *GormBackupTaskRepository) UpdateRunStatus(ctx context.Context, record *model.BackupRecord) error {
	result := r.db.WithContext(ctx).Model(&model.BackupTask{}).
		Where("id = ?", record.TaskID).
		Where("NOT EXISTS (SELECT 1 FROM backup_records WHERE task_id = ? AND id > ?)", record.TaskID, record.ID).
		UpdateColumns(map[string]any{"last_run_at": record.StartedAt, "last_status": record.Status})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 && record.Status == model.BackupRecordStatusRunning {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// SetEnabled 在校验过的配置仍然有效时切换启用状态，不重写源配置或存储关联。
func (r *GormBackupTaskRepository) SetEnabled(ctx context.Context, id uint, updatedAt time.Time, enabled bool) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.BackupTask{}).
		Where("id = ? AND updated_at = ?", id, updatedAt).
		Update("enabled", enabled)
	return result.RowsAffected != 0, result.Error
}

func (r *GormBackupTaskRepository) Update(ctx context.Context, item *model.BackupTask) error {
	return r.UpdateIfCurrent(ctx, item, nil)
}

// UpdateIfCurrent 用同一条 UPDATE 核对草稿版本。未命中时退出事务，不替换存储关联。
func (r *GormBackupTaskRepository) UpdateIfCurrent(ctx context.Context, item *model.BackupTask, expected *time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Model(item)
		if expected != nil {
			query = query.Where("updated_at = ?", *expected)
		}
		// 配置编辑与备份执行分开写入。保留零值，禁止 Save 对已删除的任务执行插入。
		result := query.Select("*").
			Omit("ID", "CreatedAt", "LastRunAt", "LastStatus", "StorageTarget", "StorageTargets", "Node").
			Updates(item)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			if expected != nil {
				return ErrBackupTaskChanged
			}
			return gorm.ErrRecordNotFound
		}
		if err := checkTaskTargets(tx, item); err != nil {
			return err
		}
		if len(item.StorageTargets) > 0 {
			return tx.Model(item).Omit("StorageTargets.*").Association("StorageTargets").Replace(item.StorageTargets)
		}
		return nil
	})
}

var ErrTaskTargetMissing = errors.New("storage target no longer exists")

// 在事务取得写锁后重新核对，避免草稿校验后存储被删除，或让关联保存重新插入旧配置。
func checkTaskTargets(tx *gorm.DB, item *model.BackupTask) error {
	if err := ensureNodeExists(tx, item.NodeID); err != nil {
		return err
	}
	ids := make(map[uint]struct{}, len(item.StorageTargets)+1)
	add := func(id uint) {
		if id > 0 {
			ids[id] = struct{}{}
		}
	}
	add(item.StorageTargetID)
	for _, target := range item.StorageTargets {
		add(target.ID)
	}
	for _, id := range model.ParseTaskIDs(item.ReplicationTargetIDs) {
		add(id)
	}
	if len(ids) == 0 {
		return nil
	}
	var count int64
	if err := tx.Model(&model.StorageTarget{}).Where("id IN ?", slices.Collect(maps.Keys(ids))).Count(&count).Error; err != nil {
		return err
	}
	if count != int64(len(ids)) {
		return ErrTaskTargetMissing
	}
	return nil
}

// syncStorageTargets 确保中间表数据一致：优先使用 StorageTargets，回退到 StorageTargetID
func (r *GormBackupTaskRepository) syncStorageTargets(ctx context.Context, item *model.BackupTask) error {
	targets := item.StorageTargets
	if len(targets) == 0 && item.StorageTargetID > 0 {
		targets = []model.StorageTarget{{ID: item.StorageTargetID}}
	}
	if len(targets) > 0 {
		return r.db.WithContext(ctx).Model(item).Omit("StorageTargets.*").Association("StorageTargets").Replace(targets)
	}
	return nil
}

// RemovalStats 统计每条成功备份的逻辑大小，不累加多个存储副本。
func (r *GormBackupTaskRepository) RemovalStats(ctx context.Context, ids []uint) (map[uint]TaskRemovalStats, error) {
	out := make(map[uint]TaskRemovalStats, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []TaskRemovalStats
	err := r.db.WithContext(ctx).Raw(archiveConflicts+`
		SELECT b.task_id, MAX(b.id) latest_id, COUNT(*) record_count,
			SUM(b.id IN (SELECT record_id FROM collisions WHERE replica=0)) shared_count,
			SUM(CASE WHEN b.locked THEN 1 ELSE 0 END) locked_count,
			SUM(CASE WHEN b.status = 'running'
				OR EXISTS (SELECT 1 FROM restore_records WHERE backup_record_id = b.id AND status = 'running')
				OR EXISTS (SELECT 1 FROM verification_records WHERE backup_record_id = b.id AND status = 'running')
				OR EXISTS (SELECT 1 FROM replication_records WHERE backup_record_id = b.id AND status = 'running')
				THEN 1 ELSE 0 END) running_count,
			SUM(CASE WHEN b.status = 'success' THEN b.file_size ELSE 0 END) total_size
		FROM backup_records b WHERE b.task_id IN ? GROUP BY b.task_id`, ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.TaskID] = row
	}
	return out, nil
}

func (r *GormBackupTaskRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 清理存储和记录后才能删除任务。不能因调度竞争或服务未接入清理流程留下孤立记录。
		result := tx.Where("id = ? AND NOT EXISTS (SELECT 1 FROM backup_records WHERE task_id = ?)", id, id).
			Delete(&model.BackupTask{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return errors.New("task missing or still has backup records")
		}
		return tx.Where("backup_task_id = ?", id).Delete(&model.BackupTaskStorageTarget{}).Error
	})
}
