package repository

import "gorm.io/gorm"

// 只写入本次操作的结果。禁止 Save 在记录已删除时重新插入，或保存预加载的旧关联。
func updateOperationResult(db *gorm.DB, id uint, item any, extra ...string) error {
	if id == 0 {
		return gorm.ErrRecordNotFound
	}
	fields := append([]string{"Status", "ErrorMessage", "CompletedAt", "DurationSeconds", "UpdatedAt"}, extra...)
	result := db.Model(item).Where("id = ? AND status = ?", id, "running").Select(fields).Updates(item)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
