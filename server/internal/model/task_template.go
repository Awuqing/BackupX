package model

import "time"

// TaskTemplate 是批量创建任务的模板。
// 用途：大规模场景（100+ 任务）下保存一份参数预设，
// 再通过"应用模板"接口一次性创建多个任务（变量替换 Name/SourcePath 等）。
//
// 模板参数由服务层编码。调用方使用详情 DTO，避免把存储内容直接暴露给浏览器。
type TaskTemplate struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"size:128;uniqueIndex;not null" json:"name"`
	Description string `gorm:"size:500" json:"description"`
	TaskType    string `gorm:"column:task_type;size:20;not null" json:"taskType"`
	// Payload 新写入为加密参数，兼容历史 JSON。
	Payload   string    `gorm:"type:text;not null" json:"-"`
	CreatedBy string    `gorm:"column:created_by;size:128" json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (TaskTemplate) TableName() string {
	return "task_templates"
}
