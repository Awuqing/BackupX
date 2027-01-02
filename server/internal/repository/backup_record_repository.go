package repository

import (
	"context"
	"errors"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type BackupRecordListOptions struct {
	RecordID           *uint
	ThroughRecordID    uint
	TaskID             *uint
	NodeID             *uint
	StorageTargetID    *uint
	AdditionalTargetID *uint
	Locked             *bool
	PartialOnly        bool
	BackupKind         string
	Query              string
	SummaryOnly        bool
	Status             string
	DateFrom           *time.Time
	DateTo             *time.Time
	Limit              int
	Offset             int
}

type BackupTimelinePoint struct {
	Date    string `json:"date"`
	Total   int64  `json:"total"`
	Success int64  `json:"success"`
	Failed  int64  `json:"failed"`
}

type NodeRunTotals struct {
	NodeID          uint
	Total           int
	Success         int
	Failed          int
	TotalBytes      int64
	DurationSeconds int64
}

type BackupRecordRepository interface {
	FileCatalogRepository
	TryUse(uint) func()
	TryRemove(uint) func()
	List(context.Context, BackupRecordListOptions) ([]model.BackupRecord, error)
	FindByID(context.Context, uint) (*model.BackupRecord, error)
	FindExecution(context.Context, uint) (*model.BackupRecord, error)
	FindRunningByTaskAndNode(context.Context, uint, uint) (*model.BackupRecord, error)
	Create(context.Context, *model.BackupRecord) error
	Update(context.Context, *model.BackupRecord) error
	FinalizeRunning(context.Context, *model.BackupRecord) (bool, error)
	UpdateRunning(context.Context, *model.BackupRecord, string) (bool, error)
	AppendCompletionLog(context.Context, uint, string) error
	SetLocked(context.Context, uint, bool) (bool, error)
	Delete(context.Context, uint) error
	ListRecent(context.Context, int) ([]model.BackupRecord, error)
	ListByTask(context.Context, uint) ([]model.BackupRecord, error)
	ListSuccessfulByTask(context.Context, uint) ([]model.BackupRecord, error)
	LatestSuccessID(context.Context, uint, time.Time) (uint, error)
	LatestFull(context.Context, uint, uint) (*model.BackupRecord, error)
	ReserveBase(context.Context, uint, uint, string) (bool, error)
	CountDependentDifferentials(context.Context, uint) (int64, error)
	CanRemove(context.Context, uint) (bool, error)
	ArchiveConflicts(context.Context) ([]ArchiveConflict, error)
	SharedArchiveTargets(context.Context) (map[uint]uint, error)
	ReplicationDestinationTaken(context.Context, uint, uint, string) (bool, error)
	Count(context.Context) (int64, error)
	CountByStatus(context.Context, BackupRecordListOptions) (map[string]int64, error)
	CountSince(context.Context, time.Time) (int64, error)
	CountSuccessSince(context.Context, time.Time) (int64, error)
	TimelineSince(context.Context, time.Time) ([]BackupTimelinePoint, error)
	StorageUsage(context.Context) ([]BackupStorageUsageItem, error)
	TargetStorageUsage(context.Context, uint, uint) (BackupStorageUsageItem, error)
	TargetRecordUsage(context.Context, uint) (count int64, size int64, err error)
	NodeRunsSince(context.Context, time.Time) ([]NodeRunTotals, error)
	RunningNodeCounts(context.Context) (map[uint]int64, error)
}

type GormBackupRecordRepository struct {
	recordAccess
	db *gorm.DB
}

func NewBackupRecordRepository(db *gorm.DB) *GormBackupRecordRepository {
	return &GormBackupRecordRepository{db: db}
}

func (r *GormBackupRecordRepository) filteredRecords(ctx context.Context, options BackupRecordListOptions) *gorm.DB {
	query := r.db.WithContext(ctx).Model(&model.BackupRecord{})
	if options.RecordID != nil {
		query = query.Where("id = ?", *options.RecordID)
	}
	if options.TaskID != nil {
		query = query.Where("task_id = ?", *options.TaskID)
	}
	if options.NodeID != nil {
		// 按实际执行记录筛选，任务迁移后仍能查到原节点的归档。
		if *options.NodeID == 0 {
			query = query.Where("(node_id = 0 OR node_id IS NULL)")
		} else {
			query = query.Where("node_id = ?", *options.NodeID)
		}
	}
	if options.StorageTargetID != nil {
		query = query.Where("storage_target_id = ?", *options.StorageTargetID)
	}
	if options.AdditionalTargetID != nil {
		query = query.Where(successfulAdditionalUpload, storageReferenceArgs(*options.AdditionalTargetID))
	}
	if options.Locked != nil {
		query = query.Where("locked = ?", *options.Locked)
	}
	if options.PartialOnly {
		// 只在主动筛选时展开直写结果。遗留空值、无效 JSON 和异步副本不参与判断。
		query = query.Where("status = ?", model.BackupRecordStatusSuccess).Where(`(
			SELECT count(DISTINCT CASE WHEN target.type = 'object'
				THEN json_extract(target.value, '$.status') END)
			FROM json_each(CASE WHEN json_valid(storage_upload_results) THEN
				CASE WHEN json_type(storage_upload_results) = 'array' THEN storage_upload_results END
			END) AS target
			WHERE CASE WHEN target.type = 'object'
				THEN json_extract(target.value, '$.status') IN ('success', 'failed') END
		) = 2`)
	}
	if options.BackupKind != "" {
		query = query.Where("backup_kind = ?", options.BackupKind)
	}
	if options.Query != "" {
		// 按字面量匹配，文件名中的 % 和 _ 不是通配符。
		query = query.Where("(instr(lower(file_name), lower(?)) > 0 OR instr(lower(checksum), lower(?)) > 0 OR instr(lower(error_message), lower(?)) > 0)", options.Query, options.Query, options.Query)
	}
	if options.Status != "" {
		query = query.Where("status = ?", options.Status)
	}
	if options.ThroughRecordID != 0 {
		query = query.Where("id <= ?", options.ThroughRecordID)
	}
	if options.DateFrom != nil {
		query = query.Where("started_at >= ?", options.DateFrom.UTC())
	}
	if options.DateTo != nil {
		query = query.Where("started_at <= ?", options.DateTo.UTC())
	}
	return query
}

func (r *GormBackupRecordRepository) CountByStatus(ctx context.Context, options BackupRecordListOptions) (map[string]int64, error) {
	return countRecordStatuses(r.filteredRecords(ctx, options))
}

func (r *GormBackupRecordRepository) List(ctx context.Context, options BackupRecordListOptions) ([]model.BackupRecord, error) {
	// Omit("Manifest")：列表不需要可能很大的清单 JSON，避免每行拖出该 TEXT 列。
	query := r.filteredRecords(ctx, options).Order("started_at desc, id desc")
	if options.SummaryOnly {
		query = query.Omit("Manifest", "LogContent", "MySQLCheckpoint", "SourceSnapshot", "PlannedTargetIDs").Preload("Task", selectRecordName).Preload("StorageTarget", selectRecordName)
	} else {
		query = query.Omit("Manifest").Preload("Task").Preload("StorageTarget").Preload("Task.StorageTarget")
	}
	if options.Limit > 0 {
		query = query.Limit(options.Limit)
	}
	if options.Offset > 0 {
		query = query.Offset(options.Offset)
	}
	var items []model.BackupRecord
	if err := query.Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormBackupRecordRepository) FindByID(ctx context.Context, id uint) (*model.BackupRecord, error) {
	var item model.BackupRecord
	if err := r.db.WithContext(ctx).Preload("Task").Preload("StorageTarget").Preload("Task.StorageTarget").First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

// FindExecution 用于 Agent 增量上报。鉴权与检查终态仅需执行标识，无需加载累积的日志和关联配置。
func (r *GormBackupRecordRepository) FindExecution(ctx context.Context, id uint) (*model.BackupRecord, error) {
	var item model.BackupRecord
	err := r.db.WithContext(ctx).Select("id", "task_id", "node_id", "status", "started_at").First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *GormBackupRecordRepository) FindRunningByTaskAndNode(ctx context.Context, taskID uint, nodeID uint) (*model.BackupRecord, error) {
	var item model.BackupRecord
	if err := r.db.WithContext(ctx).
		Where("task_id = ? AND node_id = ? AND status = ?", taskID, nodeID, model.BackupRecordStatusRunning).
		Order("id desc").
		First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

var ErrBackupTaskChanged = errors.New("backup task changed before execution")

func (r *GormBackupRecordRepository) Create(ctx context.Context, item *model.BackupRecord) error {
	db := r.db.WithContext(ctx)
	if item.TaskUpdatedAt == nil {
		return db.Create(item).Error
	}
	// 先取得 SQLite 写锁。任务恰好被修改或删除时，回滚记录，避免启动过期的写入计划。
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Task", "StorageTarget").Create(item).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&model.BackupTask{}).Where("id = ? AND updated_at = ?", item.TaskID, *item.TaskUpdatedAt).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return ErrBackupTaskChanged
		}
		return ensureNodeExists(tx, item.NodeID)
	})
}

func updateRecord(query *gorm.DB, item *model.BackupRecord) *gorm.DB {
	// Task 与 StorageTarget 是查询时预加载的只读关联。更新记录字段时忽略它们，
	// 避免已加载的旧关联把刚修改的外键（例如首个成功上传目标）覆盖回去。
	return query.Model(item).Select("*").
		Omit("ID", "CreatedAt", "Task", "StorageTarget", "Locked", "RetentionPlan").Updates(item)
}

// FinalizeRunning 一次写入 Master 的完整执行结果。迟到的回执不能改写终态或其他任务的记录。
func (r *GormBackupRecordRepository) FinalizeRunning(ctx context.Context, item *model.BackupRecord) (bool, error) {
	if item == nil || item.ID == 0 || item.TaskID == 0 || item.CompletedAt == nil ||
		(item.Status != model.BackupRecordStatusSuccess && item.Status != model.BackupRecordStatusFailed) {
		return false, errors.New("incomplete backup result")
	}
	query := r.db.WithContext(ctx).Where("task_id = ? AND status = ?", item.TaskID, model.BackupRecordStatusRunning)
	result := updateRecord(query, item)
	return result.RowsAffected == 1, result.Error
}

// UpdateRunning 仅写入 Agent 本次上报的字段。用 SQL 在最新日志末尾追加，
// 不用早先读取的副本覆盖其他请求已经写入的日志、基线或存储位置。
func (r *GormBackupRecordRepository) UpdateRunning(ctx context.Context, patch *model.BackupRecord, logAppend string) (bool, error) {
	fields := map[string]any{"status": patch.Status}
	if patch.CompletedAt != nil {
		fields["completed_at"] = patch.CompletedAt
		fields["duration_seconds"] = patch.DurationSeconds
	}
	if patch.FileName != "" {
		fields["file_name"] = patch.FileName
	}
	if patch.FileSize > 0 {
		fields["file_size"] = patch.FileSize
	}
	if patch.Checksum != "" {
		fields["checksum"] = patch.Checksum
	}
	if patch.StoragePath != "" {
		fields["storage_path"] = patch.StoragePath
	}
	if patch.StorageTargetID > 0 {
		fields["storage_target_id"] = patch.StorageTargetID
		fields["storage_transfer_mode"] = patch.StorageTransferMode
	}
	if patch.StorageUploadResults != "" {
		fields["storage_upload_results"] = patch.StorageUploadResults
	}
	if patch.ErrorMessage != "" {
		fields["error_message"] = patch.ErrorMessage
	}
	if patch.MySQLCheckpoint != "" {
		fields["mysql_checkpoint"] = patch.MySQLCheckpoint
		fields["backup_kind"] = patch.BackupKind
		fields["base_record_id"] = patch.BaseRecordID
	}
	if logAppend != "" {
		fields["log_content"] = gorm.Expr("COALESCE(log_content, '') || ?", logAppend)
	}
	result := r.db.WithContext(ctx).Model(&model.BackupRecord{}).
		Where("status = ? AND id = ?", model.BackupRecordStatusRunning, patch.ID).Updates(fields)
	return result.RowsAffected > 0, result.Error
}

func (r *GormBackupRecordRepository) Update(ctx context.Context, item *model.BackupRecord) error {
	result := updateRecord(r.db.WithContext(ctx).Where("COALESCE(retention_plan, '') = ''"), item)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// AppendCompletionLog 只追加完成后的清理与通知日志，保留其他操作刚写入的锁与恢复元数据。
func (r *GormBackupRecordRepository) AppendCompletionLog(ctx context.Context, id uint, lines string) error {
	if lines == "" {
		return nil
	}
	result := r.db.WithContext(ctx).Model(&model.BackupRecord{}).
		Where("id = ? AND status IN ?", id, []string{model.BackupRecordStatusSuccess, model.BackupRecordStatusFailed}).
		UpdateColumn("log_content", gorm.Expr("CASE WHEN COALESCE(log_content, '') = '' THEN ? ELSE log_content || ? END", lines, "\n"+lines))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// SetLocked 仅改变保留锁。备份上传期间加锁不能覆盖最新的日志与恢复元数据。
func (r *GormBackupRecordRepository) SetLocked(ctx context.Context, id uint, locked bool) (bool, error) {
	var found bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.BackupRecord{}).Where("id = ? AND COALESCE(retention_plan, '') = '' AND status <> ?", id, model.BackupRecordStatusDeleting).UpdateColumn("locked", locked)
		if result.Error != nil || result.RowsAffected > 0 {
			found = result.RowsAffected > 0
			return result.Error
		}
		var row model.BackupRecord
		if err := tx.Select("id", "node_id", "status").Take(&row, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if !locked {
			return ErrRetentionInProgress
		}
		found = true
		return cancelPendingRetention(tx, &row)
	})
	return found && err == nil, err
}

// CanRemove 在访问存储前复查锁和正在使用该备份的操作，避免依赖过期的清理候选列表。
func (r *GormBackupRecordRepository) CanRemove(ctx context.Context, id uint) (bool, error) {
	return r.canRemove(ctx, id, false)
}

func (r *GormBackupRecordRepository) canRemove(ctx context.Context, id uint, resume bool) (bool, error) {
	var allowed bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS(
		SELECT 1 FROM backup_records b WHERE b.id = ? AND b.locked = FALSE
		AND ((b.status IN ('success','failed') AND COALESCE(b.retention_plan, '') = '')
			OR (? AND b.status = 'deleting' AND b.retention_plan <> ''))
		AND NOT EXISTS (SELECT 1 FROM restore_records WHERE backup_record_id = b.id AND status = 'running')
		AND NOT EXISTS (SELECT 1 FROM verification_records WHERE backup_record_id = b.id AND status = 'running')
		AND NOT EXISTS (SELECT 1 FROM replication_records WHERE backup_record_id = b.id AND status = 'running')
	)`, id, resume).Scan(&allowed).Error
	return allowed, err
}

func (r *GormBackupRecordRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&model.BackupRecord{}, id).Error
}

func (r *GormBackupRecordRepository) ListRecent(ctx context.Context, limit int) ([]model.BackupRecord, error) {
	if limit <= 0 {
		limit = 10
	}
	return r.List(ctx, BackupRecordListOptions{Limit: limit, SummaryOnly: true})
}

func (r *GormBackupRecordRepository) ListByTask(ctx context.Context, taskID uint) ([]model.BackupRecord, error) {
	var items []model.BackupRecord
	if err := r.db.WithContext(ctx).Omit("Manifest", "LogContent", "MySQLCheckpoint").Where("task_id = ?", taskID).Order("id desc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// LatestSuccessID 与合规报表取同一份备份。按任务验证无需读取所有历史日志和清单。
func (r *GormBackupRecordRepository) LatestSuccessID(ctx context.Context, taskID uint, now time.Time) (uint, error) {
	var item model.BackupRecord
	err := r.db.WithContext(ctx).Select("id").
		Where("task_id = ? AND status = ?", taskID, model.BackupRecordStatusSuccess).
		Where("started_at <= ? AND (completed_at IS NULL OR completed_at <= ?)", now.UTC(), now.UTC()).
		Order("COALESCE(completed_at, started_at) DESC, id DESC").Limit(1).Find(&item).Error
	return item.ID, err
}

// LatestFull 只取同一执行节点最近的全量及其基线信息，避免为每次差异或日志备份读取全部历史。
func (r *GormBackupRecordRepository) LatestFull(ctx context.Context, taskID, nodeID uint) (*model.BackupRecord, error) {
	var item model.BackupRecord
	err := r.db.WithContext(ctx).Select("id", "started_at", "storage_path", "manifest", "mysql_checkpoint", "source_snapshot").
		Where("task_id = ? AND node_id = ? AND backup_kind = ? AND status = ?", taskID, nodeID, model.BackupKindFull, model.BackupRecordStatusSuccess).
		Order("COALESCE(completed_at, started_at) DESC, id DESC").Take(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *GormBackupRecordRepository) ListSuccessfulByTask(ctx context.Context, taskID uint) ([]model.BackupRecord, error) {
	var items []model.BackupRecord
	if err := r.db.WithContext(ctx).Omit("Manifest", "LogContent").Where("task_id = ? AND status = ?", taskID, "success").Order("completed_at desc, id desc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ReserveBase 在打包前登记依赖。先阻止删除，再用单条语句核对基线和执行状态，
// 避免在读取清单后基线失效，或将过期的记录对象写回覆盖日志与终态。
func (r *GormBackupRecordRepository) ReserveBase(ctx context.Context, id, baseID uint, kind string) (bool, error) {
	if kind != model.BackupKindDifferential && kind != model.BackupKindBinlog {
		return false, errors.New("unsupported dependent backup kind")
	}
	release := r.TryUse(baseID)
	if release == nil {
		return false, nil
	}
	defer release()
	result := r.db.WithContext(ctx).Model(&model.BackupRecord{}).
		Where("id = ? AND status = ?", id, model.BackupRecordStatusRunning).
		Where("(base_record_id = 0 OR (base_record_id = ? AND backup_kind = ?))", baseID, kind).
		Where(`EXISTS (SELECT 1 FROM backup_records AS base
			WHERE base.id = ? AND base.task_id = backup_records.task_id AND base.node_id = backup_records.node_id
			AND base.backup_kind = ? AND base.status = ? AND COALESCE(base.retention_plan, '') = '' AND TRIM(base.storage_path) <> '')`, baseID, model.BackupKindFull, model.BackupRecordStatusSuccess).
		UpdateColumns(map[string]any{"base_record_id": baseID, "backup_kind": kind})
	return result.RowsAffected > 0, result.Error
}

// 差异和日志的删除仍可能被撤销，全部副本确认删除前继续保护基线。
func (r *GormBackupRecordRepository) CountDependentDifferentials(ctx context.Context, baseID uint) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.BackupRecord{}).
		Where("base_record_id = ? AND backup_kind IN ? AND status IN ?", baseID, []string{model.BackupKindDifferential, model.BackupKindBinlog}, []string{model.BackupRecordStatusSuccess, model.BackupRecordStatusRunning, model.BackupRecordStatusDeleting}).
		Count(&count).Error
	return count, err
}

func (r *GormBackupRecordRepository) Count(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.BackupRecord{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *GormBackupRecordRepository) CountSince(ctx context.Context, since time.Time) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.BackupRecord{}).Where("started_at >= ?", since.UTC()).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *GormBackupRecordRepository) CountSuccessSince(ctx context.Context, since time.Time) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.BackupRecord{}).Where("started_at >= ? AND status = ?", since.UTC(), "success").Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *GormBackupRecordRepository) TimelineSince(ctx context.Context, since time.Time) ([]BackupTimelinePoint, error) {
	var items []BackupTimelinePoint
	query := `
		SELECT
			strftime('%Y-%m-%d', started_at) AS date,
			COUNT(*) AS total,
			SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END) AS success,
			SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END) AS failed
		FROM backup_records
		WHERE started_at >= ?
		GROUP BY strftime('%Y-%m-%d', started_at)
		ORDER BY date ASC
	`
	if err := r.db.WithContext(ctx).Raw(query, since.UTC()).Scan(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// RunningNodeCounts 为一次节点池调度提供同一时刻的负载，不读取任何备份内容。
func (r *GormBackupRecordRepository) RunningNodeCounts(ctx context.Context) (map[uint]int64, error) {
	var rows []struct {
		NodeID uint
		Total  int64
	}
	if err := r.db.WithContext(ctx).Model(&model.BackupRecord{}).
		Select("node_id, COUNT(*) AS total").Where("status = ?", model.BackupRecordStatusRunning).
		Group("node_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	counts := make(map[uint]int64, len(rows))
	for _, row := range rows {
		counts[row.NodeID] = row.Total
	}
	return counts, nil
}

// NodeRunsSince 按实际执行节点统计，耗时与文件大小只计入成功的备份。
func (r *GormBackupRecordRepository) NodeRunsSince(ctx context.Context, since time.Time) ([]NodeRunTotals, error) {
	var items []NodeRunTotals
	const query = `
		SELECT COALESCE(node_id, 0) AS node_id, COUNT(*) AS total,
		       SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END) AS success,
		       SUM(CASE WHEN status = 'failed' THEN 1 ELSE 0 END) AS failed,
		       SUM(CASE WHEN status = 'success' THEN file_size ELSE 0 END) AS total_bytes,
		       SUM(CASE WHEN status = 'success' THEN duration_seconds ELSE 0 END) AS duration_seconds
		FROM backup_records
		WHERE started_at >= ?
		GROUP BY COALESCE(node_id, 0)`
	if err := r.db.WithContext(ctx).Raw(query, since.UTC()).Scan(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// TargetRecordUsage 与记录列表的主存储筛选同口径，单目标查询不重复聚合所有目标。
func (r *GormBackupRecordRepository) TargetRecordUsage(ctx context.Context, id uint) (int64, int64, error) {
	var usage struct{ Total, Size int64 }
	if err := r.db.WithContext(ctx).Model(&model.BackupRecord{}).
		Select("COUNT(*) AS total, COALESCE(SUM(file_size), 0) AS size").
		Where("storage_target_id = ?", id).Scan(&usage).Error; err != nil {
		return 0, 0, err
	}
	return usage.Total, usage.Size, nil
}
