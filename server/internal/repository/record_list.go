package repository

import "gorm.io/gorm"

// 列表只需要关联对象的显示字段，避免预加载文件清单、备份日志和配置密文。
func selectRecordName(db *gorm.DB) *gorm.DB {
	return db.Select("id", "name")
}

func selectBackupFile(db *gorm.DB) *gorm.DB {
	return db.Select("id", "file_name")
}
