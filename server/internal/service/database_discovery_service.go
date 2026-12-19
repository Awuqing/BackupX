package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type DatabaseDiscoverInput struct {
	Type     string `json:"type" binding:"required,oneof=mysql postgresql"`
	Host     string `json:"host" binding:"required,max=255"`
	Port     int    `json:"port" binding:"required,min=1,max=65535"`
	User     string `json:"user" binding:"required,max=100"`
	Password string `json:"password" binding:"required,max=255"`
	// NodeID 执行发现的节点。0 或本机 → Master 本地执行；
	// 远程节点 → 通过 Agent RPC 下发 discover_db 命令，目标主机在该节点视角解析。
	NodeID uint `json:"nodeId"`
}

type DatabaseDiscoverResult struct {
	Databases []string `json:"databases"`
}

// 旧版 Agent 可能携带数据库客户端输出。只接受库名，失败原因不直接落库或返回浏览器。
func discoveryCommandResult(report AgentCommandResult) AgentCommandResult {
	if !report.Success {
		return AgentCommandResult{ErrorMessage: "远程数据库发现失败，请检查节点客户端、网络和数据库权限"}
	}
	invalid := AgentCommandResult{ErrorMessage: "Agent 返回的数据库列表格式错误"}
	var envelope struct {
		Databases json.RawMessage `json:"databases"`
	}
	if err := json.Unmarshal(report.Result, &envelope); err != nil {
		return invalid
	}
	var result DatabaseDiscoverResult
	if err := json.Unmarshal(envelope.Databases, &result.Databases); err != nil {
		return invalid
	}
	// 兼容旧版 Agent 返回的空库列表 null。
	if result.Databases == nil {
		result.Databases = []string{}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return invalid
	}
	return AgentCommandResult{Success: true, Result: encoded}
}

type DatabaseDiscoveryService struct {
	executor backup.CommandExecutor
	nodeRepo repository.NodeRepository
	agentRPC DatabaseDiscoveryAgentRPC
}

// DatabaseDiscoveryAgentRPC 封装 AgentService 的同步 RPC 能力以避免循环依赖。
type DatabaseDiscoveryAgentRPC interface {
	EnqueueCommand(ctx context.Context, nodeID uint, cmdType string, payload any) (uint, error)
	WaitForCommandResult(ctx context.Context, cmdID uint, timeout time.Duration) (*model.AgentCommand, error)
}

func NewDatabaseDiscoveryService(executor backup.CommandExecutor) *DatabaseDiscoveryService {
	return &DatabaseDiscoveryService{executor: executor}
}

// SetClusterDependencies 注入集群依赖，启用远程节点发现。
// 可选注入：未注入时仅支持在 Master 本地发现。
func (s *DatabaseDiscoveryService) SetClusterDependencies(nodeRepo repository.NodeRepository, rpc DatabaseDiscoveryAgentRPC) {
	s.nodeRepo = nodeRepo
	s.agentRPC = rpc
}

func (s *DatabaseDiscoveryService) Discover(ctx context.Context, input DatabaseDiscoverInput) (*DatabaseDiscoverResult, error) {
	dbType := strings.TrimSpace(strings.ToLower(input.Type))
	if dbType != "mysql" && dbType != "postgresql" {
		return nil, apperror.BadRequest("DATABASE_DISCOVER_INVALID_TYPE", "不支持的数据库类型", nil)
	}
	input.Type, input.Host, input.User = dbType, strings.TrimSpace(input.Host), strings.TrimSpace(input.User)
	password := strings.TrimSpace(input.Password)
	if input.Host == "" || input.Port < 1 || input.Port > 65535 || input.User == "" || password == "" || password == backupTaskMaskedValue {
		return nil, apperror.BadRequest("DATABASE_DISCOVER_INVALID", "请填写有效的数据库连接信息和密码", nil)
	}
	// 显式指定节点时必须先确认身份。不能把失效的远端绑定回退到 Master。
	if input.NodeID != 0 {
		if s.nodeRepo == nil {
			return nil, apperror.New(503, "DATABASE_DISCOVER_UNAVAILABLE", "无法确认数据库发现的执行节点", nil)
		}
		node, err := s.nodeRepo.FindByID(ctx, input.NodeID)
		if err != nil {
			return nil, apperror.Internal("DATABASE_DISCOVER_NODE_LOOKUP_FAILED", "无法读取节点", err)
		}
		if node == nil {
			return nil, apperror.BadRequest("DATABASE_DISCOVER_NODE_NOT_FOUND", "指定的节点不存在", nil)
		}
		if !node.IsLocal {
			if s.agentRPC == nil {
				return nil, apperror.New(503, "DATABASE_DISCOVER_UNAVAILABLE", "远程数据库发现不可用", nil)
			}
			return s.discoverViaAgent(ctx, node, input)
		}
	}
	// 本地执行
	databases, err := backup.DiscoverDatabases(ctx, s.executor, backup.DiscoverRequest{
		Type:     dbType,
		Host:     input.Host,
		Port:     input.Port,
		User:     input.User,
		Password: input.Password,
	})
	if err != nil {
		// 统一映射为 BadRequest，便于前端显示
		return nil, apperror.BadRequest("DATABASE_DISCOVER_FAILED", sanitizeMessage(err.Error()), err)
	}
	return &DatabaseDiscoverResult{Databases: databases}, nil
}

// discoverViaAgent 在已确认的在线节点上列出数据库。
func (s *DatabaseDiscoveryService) discoverViaAgent(ctx context.Context, node *model.Node, input DatabaseDiscoverInput) (*DatabaseDiscoverResult, error) {
	if node.Status != model.NodeStatusOnline {
		return nil, apperror.BadRequest("NODE_OFFLINE", fmt.Sprintf("节点 %s 当前离线，无法执行数据库发现", node.Name), nil)
	}
	cmdID, err := s.agentRPC.EnqueueCommand(ctx, node.ID, model.AgentCommandTypeDiscoverDB, map[string]any{
		"type":     input.Type,
		"host":     input.Host,
		"port":     input.Port,
		"user":     input.User,
		"password": input.Password,
	})
	if err != nil {
		return nil, apperror.Internal("AGENT_COMMAND_ENQUEUE_FAILED", "无法下发数据库发现命令", err)
	}
	cmd, err := s.agentRPC.WaitForCommandResult(ctx, cmdID, agentReadTimeout)
	if err != nil {
		return nil, err
	}
	if cmd.Status != model.AgentCommandStatusSucceeded {
		msg := strings.TrimSpace(cmd.ErrorMessage)
		if msg == "" {
			msg = fmt.Sprintf("命令状态: %s", cmd.Status)
		}
		return nil, apperror.BadRequest("DATABASE_DISCOVER_FAILED", sanitizeMessage(msg), nil)
	}
	var result DatabaseDiscoverResult
	if err := json.Unmarshal([]byte(cmd.Result), &result); err != nil {
		return nil, apperror.Internal("AGENT_RESULT_INVALID", "Agent 返回结果格式错误", err)
	}
	return &result, nil
}
