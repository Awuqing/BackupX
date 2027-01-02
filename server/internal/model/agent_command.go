package model

import (
	"slices"
	"time"
)

// AgentCommand 状态常量
const (
	AgentCommandStatusPending    = "pending"    // 待 Agent 拉取
	AgentCommandStatusDispatched = "dispatched" // Agent 已领取，正在执行
	AgentCommandStatusSucceeded  = "succeeded"  // 执行成功
	AgentCommandStatusFailed     = "failed"     // 执行失败
	AgentCommandStatusTimeout    = "timeout"    // 超时未完成
	AgentCommandStatusCanceled   = "canceled"   // 请求方不再等待读取结果
)

// AgentCommand 类型常量
const (
	// AgentCommandTypeRunTask 运行指定备份任务
	// Payload: {"taskId": 123, "recordId": 456}
	AgentCommandTypeRunTask = "run_task"
	// AgentCommandTypeListDir 远程列目录（用于文件备份时的目录浏览器）
	// Payload: {"path": "/var/log"}
	// Result:  {"entries": [{"name":"...", "path":"...", "isDir":true, "size":0}]}
	AgentCommandTypeListDir = "list_dir"
	// AgentCommandTypeRestoreRecord 在 Agent 节点上恢复指定备份记录
	// Payload: {"restoreRecordId": 789}
	// Agent 拉 /api/agent/restores/:id/spec 获取完整规格后执行恢复
	AgentCommandTypeRestoreRecord = "restore_record"
	// AgentCommandTypeDiscoverDB 在 Agent 节点上发现数据库列表
	// Payload: {"type": "mysql", "host": "...", "port": 3306, "user": "...", "password": "..."}
	// Result:  {"databases": ["db1", "db2"]}
	AgentCommandTypeDiscoverDB = "discover_db"
	// AgentCommandTypeDeleteStorageObject 在 Agent 节点上删除指定存储对象
	// Payload: {"targetType": "local_disk", "targetConfig": {...}, "storagePath": "tasks/1/x.tar.gz"}
	// 用于跨节点 local_disk 场景：Master 删记录时请求 Agent 清理其本地备份文件。
	// 自动轮转通过 RetentionRecordID 跟踪回执，手动删除仍为 best-effort。
	AgentCommandTypeDeleteStorageObject = "delete_storage_object"
)

// AgentCommand 代表 Master 发给某个 Agent 节点的待执行命令。
// 使用简单的数据库队列实现：Agent 通过 token 定期轮询本节点 pending 命令，
// 执行后回写状态与结果。Master 侧通过定时检查把超时的命令标记为 timeout。
type AgentCommand struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	NodeID       uint       `gorm:"column:node_id;not null;index:idx_agent_commands_node_status,priority:1" json:"nodeId"`
	Type         string     `gorm:"size:32;index;not null" json:"type"`
	Status       string     `gorm:"size:20;not null;default:'pending';index:idx_agent_commands_node_status,priority:2;index:idx_agent_commands_status_dispatched,priority:1;index:idx_agent_commands_status_created,priority:1" json:"status"`
	Payload      string     `gorm:"type:text" json:"payload"` // 普通命令为 JSON，私密命令入队时加密
	Result       string     `gorm:"type:text" json:"result"`  // JSON（成功结果）
	ErrorMessage string     `gorm:"column:error_message;type:text" json:"errorMessage"`
	DispatchedAt *time.Time `gorm:"column:dispatched_at;index:idx_agent_commands_status_dispatched,priority:2" json:"dispatchedAt,omitempty"`
	CompletedAt  *time.Time `gorm:"column:completed_at" json:"completedAt,omitempty"`
	// 超时状态和补偿标记一起落库。关联记录写回成功后清除，允许跨轮次重试。
	TimeoutPending bool `gorm:"not null;default:false;index" json:"-"`
	// 仅供 Master 关联自动清理回执，不能从 Agent 返回值或已清空的私密载荷推断。
	RetentionRecordID uint      `json:"-"`
	CreatedAt         time.Time `gorm:"index:idx_agent_commands_status_created,priority:2" json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

func (AgentCommand) TableName() string {
	return "agent_commands"
}

// PrivateAgentCommandTypes 这些命令可能包含数据库密码或存储配置，只有待领取阶段需要保留参数。
func PrivateAgentCommandTypes() []string {
	return []string{AgentCommandTypeDiscoverDB, AgentCommandTypeDeleteStorageObject}
}

func (c AgentCommand) HasPrivatePayload() bool {
	return slices.Contains(PrivateAgentCommandTypes(), c.Type)
}
