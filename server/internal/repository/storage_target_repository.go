package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"backupx/server/internal/model"
	"gorm.io/gorm"
)

type StorageTargetRepository interface {
	List(context.Context) ([]model.StorageTarget, error)
	FindByID(context.Context, uint) (*model.StorageTarget, error)
	FindByName(context.Context, string) (*model.StorageTarget, error)
	Create(context.Context, *model.StorageTarget) error
	Update(context.Context, *model.StorageTarget) error
	UpdateIfCurrent(context.Context, *model.StorageTarget, *model.StorageTarget) (bool, error)
	RenewRetentionSecret(context.Context, *model.StorageTarget, *model.StorageTarget) (bool, error)
	SaveTestResult(context.Context, *model.StorageTarget) (bool, error)
	ToggleStar(context.Context, uint) error
	References(context.Context, uint) (*StorageReferences, error)
	DeleteIfUnused(context.Context, uint, *time.Time) (bool, error)
}

type GormStorageTargetRepository struct {
	db *gorm.DB
}

func NewStorageTargetRepository(db *gorm.DB) *GormStorageTargetRepository {
	return &GormStorageTargetRepository{db: db}
}

func (r *GormStorageTargetRepository) List(ctx context.Context) ([]model.StorageTarget, error) {
	var items []model.StorageTarget
	if err := r.db.WithContext(ctx).Order("starred desc, updated_at desc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (r *GormStorageTargetRepository) FindByID(ctx context.Context, id uint) (*model.StorageTarget, error) {
	var item model.StorageTarget
	if err := r.db.WithContext(ctx).First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormStorageTargetRepository) FindByName(ctx context.Context, name string) (*model.StorageTarget, error) {
	var item model.StorageTarget
	if err := r.db.WithContext(ctx).Where("name = ?", name).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &item, nil
}

func (r *GormStorageTargetRepository) Create(ctx context.Context, item *model.StorageTarget) error {
	if item.Enabled {
		return r.db.WithContext(ctx).Create(item).Error
	}
	// 默认值为 true 时 GORM 会覆盖显式传入的 false，事务内恢复停用状态。
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		if err := tx.Model(item).UpdateColumn("enabled", false).Error; err != nil {
			return err
		}
		item.Enabled = false
		return nil
	})
}

const retentionTargetRecords = `SELECT b.id FROM backup_records b, json_each(b.retention_plan, '$.Objects') obj
	WHERE b.status = 'deleting' AND json_extract(obj.value, '$.storageTargetId') = ?`

// 配置修改与清理计划互斥，覆盖每一个副本。保留改名等不改变连接身份的编辑。
func (r *GormStorageTargetRepository) editableTarget(ctx context.Context, item *model.StorageTarget) *gorm.DB {
	return r.db.WithContext(ctx).Model(item).Where(`(type = ? AND config_ciphertext = ?) OR NOT EXISTS (`+retentionTargetRecords+`)`,
		item.Type, item.ConfigCiphertext, item.ID)
}

func (r *GormStorageTargetRepository) Update(ctx context.Context, item *model.StorageTarget) error {
	result := r.editableTarget(ctx, item).Select("*").Omit("ID", "CreatedAt", "Starred").Updates(item)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateIfCurrent 将版本核对与保存放在同一条语句里。只改元数据时，保留并发连接测试的最新结果。
func (r *GormStorageTargetRepository) UpdateIfCurrent(ctx context.Context, item, previous *model.StorageTarget) (bool, error) {
	skip := []string{"ID", "CreatedAt", "Starred"}
	if previous.ConfigCiphertext == item.ConfigCiphertext {
		skip = append(skip, "LastTestedAt", "LastTestStatus", "LastTestMessage")
	}
	result := r.editableTarget(ctx, item).
		Where("id = ? AND updated_at = ?", previous.ID, previous.UpdatedAt).
		Select("*").Omit(skip...).Updates(item)
	if result.Error == nil && result.RowsAffected == 0 {
		var n int64
		if err := r.db.WithContext(ctx).Model(&model.StorageTarget{}).Where("id = ? AND updated_at = ?", previous.ID, previous.UpdatedAt).Count(&n).Error; err != nil {
			return false, err
		}
		if n != 0 {
			return false, ErrRetentionInProgress
		}
	}
	return result.RowsAffected > 0, result.Error
}

// RenewRetentionSecret 只用于服务层已核实身份且通过连接测试的密钥续期。
// 先条件写入取得 SQLite 写锁，再迁移所有引用。旧计划缺少版本或含该目标的
// Agent 命令时整笔回滚，绝不修改已下发的参数或把旧命令视为已完成。
func (r *GormStorageTargetRepository) RenewRetentionSecret(ctx context.Context, item, previous *model.StorageTarget) (bool, error) {
	if item.ID != previous.ID || item.Type != previous.Type {
		return false, ErrRetentionInProgress
	}
	var saved bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(item).Where("id = ? AND updated_at = ? AND type = ? AND config_ciphertext = ?",
			previous.ID, previous.UpdatedAt, previous.Type, previous.ConfigCiphertext).
			Select("*").Omit("ID", "CreatedAt", "Starred").Updates(item)
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		var rows []model.BackupRecord
		if err := tx.Select("id", "retention_plan").Where("id IN ("+retentionTargetRecords+")", item.ID).Find(&rows).Error; err != nil {
			return err
		}
		oldVersion, newVersion := RetentionTargetVersion(previous), RetentionTargetVersion(item)
		for i := range rows {
			row := &rows[i]
			var plan retentionPlan
			if err := json.Unmarshal([]byte(row.RetentionPlan), &plan); err != nil {
				return err
			}
			if _, remote := plan.Commands[item.ID]; remote || plan.Versions[item.ID] != oldVersion {
				return ErrRetentionInProgress
			}
			plan.Versions[item.ID] = newVersion
			if err := saveRetention(tx, row, &plan); err != nil {
				return err
			}
		}
		saved = true
		return nil
	})
	return saved && err == nil, err
}

// SaveTestResult 仅更新本次测试的字段。连接配置已变、目标已删除或结果已过期时丢弃。
func (r *GormStorageTargetRepository) SaveTestResult(ctx context.Context, item *model.StorageTarget) (bool, error) {
	result := r.db.WithContext(ctx).Model(&model.StorageTarget{}).
		Where("id = ? AND config_ciphertext = ?", item.ID, item.ConfigCiphertext).
		Where("last_tested_at IS NULL OR last_tested_at <= ?", item.LastTestedAt).
		UpdateColumns(map[string]any{"last_tested_at": item.LastTestedAt, "last_test_status": item.LastTestStatus, "last_test_message": item.LastTestMessage})
	return result.RowsAffected > 0, result.Error
}

func (r *GormStorageTargetRepository) ToggleStar(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Model(&model.StorageTarget{}).Where("id = ?", id).UpdateColumn("starred", gorm.Expr("NOT starred")).Error
}

func (r *GormStorageTargetRepository) DeleteIfUnused(ctx context.Context, id uint, expected *time.Time) (bool, error) {
	// 与预览使用相同条件，单条语句避免检查和删除之间插入新的引用。
	query := `DELETE FROM storage_targets WHERE id = @target AND
		(SELECT ` + storageRemovable + ` FROM (` + storageReferenceCounts + `))`
	args := storageReferenceArgs(id)
	if expected != nil {
		query += " AND updated_at = @revision"
		args["revision"] = *expected
	}
	result := r.db.WithContext(ctx).Exec(query, args)
	return result.RowsAffected == 1, result.Error
}
