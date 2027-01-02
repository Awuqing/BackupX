package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"backupx/server/internal/apperror"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

// 主控直接执行的记录可能没有节点行，使用与本机节点相同的系统标识。
const localNodeOS = runtime.GOOS

// NodeSummary is the API response for node listings.
type NodeSummary struct {
	ID               uint      `json:"id"`
	Name             string    `json:"name"`
	Hostname         string    `json:"hostname"`
	IPAddress        string    `json:"ipAddress"`
	Status           string    `json:"status"`
	IsLocal          bool      `json:"isLocal"`
	OS               string    `json:"os"`
	Arch             string    `json:"arch"`
	AgentVersion     string    `json:"agentVersion"`
	VersionStatus    string    `json:"versionStatus"`
	QueueUnavailable bool      `json:"queueUnavailable,omitempty"`
	LastSeen         time.Time `json:"lastSeen"`
	MaxConcurrent    int       `json:"maxConcurrent"`
	BandwidthLimit   string    `json:"bandwidthLimit"`
	Labels           string    `json:"labels"`
	CreatedAt        time.Time `json:"createdAt"`
	Queue            NodeQueue `json:"queue"`
	RunningTasks     int       `json:"runningTasks"`
	LastError        string    `json:"lastError,omitempty"`
	Health           string    `json:"health"`
}

type NodeQueue struct {
	Pending          int        `json:"pending"`
	Dispatched       int        `json:"dispatched"`
	Depth            int        `json:"depth"`
	Timeouts         int        `json:"timeouts"`
	RecentFailures   int        `json:"recentFailures"`
	OldestActiveAt   *time.Time `json:"oldestActiveAt,omitempty"`
	OldestActiveAgeS int        `json:"oldestActiveAgeSeconds"`
}

// NodeCreateInput is the input for creating a new remote node.
type NodeCreateInput struct {
	Name string `json:"name" binding:"required"`
}

// NodeUpdateInput 是编辑节点的输入。
type NodeUpdateInput struct {
	Name           string `json:"name" binding:"required"`
	MaxConcurrent  int    `json:"maxConcurrent"`
	BandwidthLimit string `json:"bandwidthLimit" binding:"max=32"`
	// Labels CSV；同时作为调度器的节点池标签（task.NodePoolTag 对齐的值）。
	Labels string `json:"labels" binding:"max=500"`
}

// NodeService manages the cluster nodes.
type NodeService struct {
	repo       repository.NodeRepository
	agentRPC   NodeAgentRPC
	cmdRepo    repository.AgentCommandRepository
	version    string
	background BackgroundRunner
}

// NodeAgentRPC 抽象 Agent 远程调用能力（避免 service 内循环依赖）。
// 由 AgentService 实现；当 Agent 未启用时可不注入，远程目录浏览返回提示。
type NodeAgentRPC interface {
	EnqueueCommand(ctx context.Context, nodeID uint, cmdType string, payload any) (uint, error)
	WaitForCommandResult(ctx context.Context, cmdID uint, timeout time.Duration) (*model.AgentCommand, error)
}

func NewNodeService(repo repository.NodeRepository, version string) *NodeService {
	return &NodeService{repo: repo, version: version}
}

func (s *NodeService) SetBackgroundRunner(runner BackgroundRunner) {
	s.background = runner
}

// SetAgentRPC 注入 Agent RPC 能力，启用远程目录浏览。
func (s *NodeService) SetAgentRPC(rpc NodeAgentRPC) {
	s.agentRPC = rpc
}

func (s *NodeService) SetAgentCommandRepository(cmdRepo repository.AgentCommandRepository) {
	s.cmdRepo = cmdRepo
}

// EnsureLocalNode creates the default "local" node if it does not exist.
func (s *NodeService) EnsureLocalNode(ctx context.Context) error {
	existing, err := s.repo.FindLocal(ctx)
	if err != nil {
		return err
	}
	hostname, err := os.Hostname()
	if err != nil {
		return fmt.Errorf("read local hostname: %w", err)
	}
	if existing != nil {
		existing.Status = model.NodeStatusOnline
		existing.LastSeen = time.Now().UTC()
		existing.Hostname = hostname
		existing.IPAddress = detectLocalIP()
		existing.AgentVer = s.version
		existing.OS = localNodeOS
		existing.Arch = runtime.GOARCH
		return s.repo.UpdateHeartbeat(ctx, existing)
	}
	token, err := generateToken()
	if err != nil {
		return fmt.Errorf("generate local token: %w", err)
	}
	node := &model.Node{
		Name:      "本机 (Local)",
		Hostname:  hostname,
		IPAddress: detectLocalIP(),
		Token:     token,
		Status:    model.NodeStatusOnline,
		IsLocal:   true,
		OS:        localNodeOS,
		Arch:      runtime.GOARCH,
		AgentVer:  s.version,
		LastSeen:  time.Now().UTC(),
	}
	return s.repo.Create(ctx, node)
}

func (s *NodeService) List(ctx context.Context) ([]NodeSummary, error) {
	nodes, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	queueByNode, unavailable := s.loadQueueSummaries(ctx)
	result := make([]NodeSummary, len(nodes))
	for i, n := range nodes {
		result[i] = s.toNodeSummary(&n, queueByNode[n.ID], unavailable)
	}
	return result, nil
}

func (s *NodeService) Get(ctx context.Context, id uint) (*NodeSummary, error) {
	node, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, apperror.New(http.StatusNotFound, "NODE_NOT_FOUND", "节点不存在", nil)
	}
	queueByNode, unavailable := s.loadQueueSummaries(ctx)
	summary := s.toNodeSummary(node, queueByNode[node.ID], unavailable)
	return &summary, nil
}

func (s *NodeService) loadQueueSummaries(ctx context.Context) (map[uint]repository.AgentCommandQueueSummary, bool) {
	if s.cmdRepo == nil {
		return nil, false
	}
	summaries, err := s.cmdRepo.NodeQueueSummaries(ctx)
	return summaries, err != nil
}

func (s *NodeService) toNodeSummary(node *model.Node, queue repository.AgentCommandQueueSummary, unavailable bool) NodeSummary {
	// 以 LastSeen 实时推导状态，避免读到后台监控尚未刷新的过期 "online"。
	effStatus := node.EffectiveStatus(time.Now().UTC())
	summary := NodeSummary{
		ID:               node.ID,
		Name:             node.Name,
		Hostname:         node.Hostname,
		IPAddress:        node.IPAddress,
		Status:           effStatus,
		IsLocal:          node.IsLocal,
		OS:               node.OS,
		Arch:             node.Arch,
		AgentVersion:     node.AgentVer,
		VersionStatus:    resolveVersionStatus(*node, s.version),
		QueueUnavailable: unavailable,
		LastSeen:         node.LastSeen,
		MaxConcurrent:    node.MaxConcurrent,
		BandwidthLimit:   node.BandwidthLimit,
		Labels:           node.Labels,
		CreatedAt:        node.CreatedAt,
		Queue: NodeQueue{
			Pending:        queue.Pending,
			Dispatched:     queue.Dispatched,
			Depth:          queue.Depth,
			Timeouts:       queue.Timeouts,
			RecentFailures: queue.RecentFailures,
			OldestActiveAt: queue.OldestActiveAt,
		},
		RunningTasks: queue.Running,
		LastError:    queue.LastError,
		Health:       nodeHealth(effStatus, queue),
	}
	if unavailable && effStatus == model.NodeStatusOnline {
		summary.Health = "unknown"
	}
	if queue.OldestActiveAt != nil {
		summary.Queue.OldestActiveAgeS = int(time.Since(*queue.OldestActiveAt).Seconds())
	}
	return summary
}

func nodeHealth(status string, queue repository.AgentCommandQueueSummary) string {
	if status != model.NodeStatusOnline {
		return "offline"
	}
	if queue.RecentFailures > 0 {
		return "degraded"
	}
	return "healthy"
}

// Create registers a new remote node and returns its authentication token.
func (s *NodeService) Create(ctx context.Context, input NodeCreateInput) (string, error) {
	name := strings.TrimSpace(input.Name)
	if err := validateNodeName(name); err != nil {
		return "", err
	}
	token, err := generateToken()
	if err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	node := &model.Node{
		Name:     name,
		Token:    token,
		Status:   model.NodeStatusOffline,
		IsLocal:  false,
		LastSeen: time.Now().UTC(),
	}
	if err := s.repo.Create(ctx, node); err != nil {
		return "", err
	}
	return token, nil
}

func (s *NodeService) References(ctx context.Context, id uint) (*repository.NodeReferences, error) {
	refs, err := s.repo.References(ctx, id)
	if err != nil {
		return nil, apperror.Internal("NODE_REFERENCES_FAILED", "无法核对节点关联", err)
	}
	if refs == nil {
		return nil, apperror.New(http.StatusNotFound, "NODE_NOT_FOUND", "节点不存在", nil)
	}
	return refs, nil
}

func (s *NodeService) Delete(ctx context.Context, id uint, expectedName string) error {
	refs, err := s.References(ctx, id)
	if err != nil {
		return err
	}
	switch {
	case refs.IsLocal:
		return apperror.BadRequest("NODE_DELETE_LOCAL", "无法删除本机节点", nil)
	case expectedName != "" && refs.Name != expectedName:
		return apperror.Conflict("NODE_CHANGED", "节点名称已变更，请刷新后核对", nil)
	case refs.TaskCount > 0:
		return apperror.BadRequest("NODE_HAS_TASKS", fmt.Sprintf("节点仍绑定 %d 个备份任务，请先迁移任务", refs.TaskCount), nil)
	case refs.RunningCount+refs.RestoreCount+refs.CommandCount > 0:
		return apperror.Conflict("NODE_BUSY", "节点仍有排队或执行中的操作，请稍后再试", nil)
	case refs.BackupCount > 0:
		return apperror.Conflict("NODE_HAS_BACKUPS", fmt.Sprintf("仍有 %d 份历史备份需要此节点恢复，请保留节点", refs.BackupCount), nil)
	}
	deleted, err := s.repo.DeleteIfUnused(ctx, id, refs.Name)
	if err != nil {
		return apperror.Internal("NODE_DELETE_FAILED", "删除节点失败", err)
	}
	if !deleted {
		return apperror.Conflict("NODE_CHANGED", "节点或关联已变更，请刷新后核对", nil)
	}
	return nil
}

// ListDirectory lists the contents of a directory on the local node.
func (s *NodeService) ListDirectory(ctx context.Context, nodeID uint, path string) ([]DirEntry, error) {
	node, err := s.repo.FindByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, apperror.New(http.StatusNotFound, "NODE_NOT_FOUND", "节点不存在", nil)
	}
	if !node.IsLocal {
		// 远程节点：通过 Agent 命令队列做同步 RPC
		return s.remoteListDirectory(ctx, node, path)
	}

	cleanPath := filepath.Clean(path)
	entries, err := os.ReadDir(cleanPath)
	if err != nil {
		return nil, apperror.BadRequest("NODE_FS_READ_ERROR", fmt.Sprintf("无法读取目录: %s", err.Error()), err)
	}

	result := make([]DirEntry, 0, len(entries))
	for _, entry := range entries {
		info, _ := entry.Info()
		size := int64(0)
		if info != nil {
			size = info.Size()
		}
		result = append(result, DirEntry{
			Name:  entry.Name(),
			Path:  filepath.Join(cleanPath, entry.Name()),
			IsDir: entry.IsDir(),
			Size:  size,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].IsDir != result[j].IsDir {
			return result[i].IsDir
		}
		return result[i].Name < result[j].Name
	})
	return result, nil
}

// OfflineThreshold 节点被判定为离线的心跳超时阈值，与 model.EffectiveStatus 共用同一阈值，
// 保证「后台监控持久化的 offline」与「读路径实时推导的 offline」判定一致。
const OfflineThreshold = model.OfflineGracePeriod

// StartOfflineMonitor 启动后台 goroutine，定期把超时未心跳的节点标记为离线。
// 传入的 ctx 被取消后退出。
func (s *NodeService) StartOfflineMonitor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	startBackgroundMonitor(s.background, ctx, func(runCtx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				threshold := time.Now().UTC().Add(-OfflineThreshold)
				_, _ = s.repo.MarkStaleOffline(runCtx, threshold)
			}
		}
	})
}

// Heartbeat updates the node status when an agent reports in.
func (s *NodeService) Heartbeat(ctx context.Context, token string, hostname string, ip string, agentVer string, osName string, archName string) error {
	node, err := s.repo.FindByToken(ctx, token)
	if err != nil {
		return err
	}
	if node == nil || node.IsLocal {
		return apperror.Unauthorized("NODE_INVALID_TOKEN", "无效的节点认证令牌", nil)
	}
	node.Status = model.NodeStatusOnline
	node.Hostname = hostname
	node.IPAddress = ip
	node.AgentVer = agentVer
	// 旧 Agent 可能不报告系统。保留已知值，不能拿主控系统推断远端路径。
	if reported := strings.TrimSpace(osName); reported != "" {
		node.OS = reported
	}
	if strings.TrimSpace(archName) != "" {
		node.Arch = archName
	} else {
		node.Arch = runtime.GOARCH
	}
	node.LastSeen = time.Now().UTC()
	return s.repo.UpdateHeartbeat(ctx, node)
}

// Update 编辑节点名称。
func (s *NodeService) Update(ctx context.Context, id uint, input NodeUpdateInput) (*NodeSummary, error) {
	node, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, apperror.New(http.StatusNotFound, "NODE_NOT_FOUND", "节点不存在", nil)
	}
	node.Name = strings.TrimSpace(input.Name)
	if err := validateNodeName(node.Name); err != nil {
		return nil, err
	}
	if input.MaxConcurrent < 0 {
		return nil, apperror.BadRequest("NODE_INVALID", "并发上限不能为负数", nil)
	}
	node.MaxConcurrent = input.MaxConcurrent
	node.BandwidthLimit = strings.TrimSpace(input.BandwidthLimit)
	node.Labels = normalizeLabels(input.Labels)
	if err := s.repo.UpdateSettings(ctx, node); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// normalizeLabels 规整 CSV labels：去空白、去空 token、去重、保持首次出现顺序。
// 输入 "  prod, db , prod ,high-mem " → "prod,db,high-mem"
func normalizeLabels(raw string) string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, token := range strings.Split(raw, ",") {
		label := strings.TrimSpace(token)
		if label == "" {
			continue
		}
		if _, dup := seen[label]; dup {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	return strings.Join(out, ",")
}

// DirEntry represents a file or directory in a node's file system.
type DirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
}

// remoteListDirectory 通过命令队列下发 list_dir 给 Agent 并同步等待结果。
// Agent 必须在线，且响应需在 15s 内返回，否则返回超时错误。
func (s *NodeService) remoteListDirectory(ctx context.Context, node *model.Node, path string) ([]DirEntry, error) {
	if s.agentRPC == nil {
		return nil, apperror.BadRequest("NODE_REMOTE_FS_NOT_SUPPORTED", "远程目录浏览未启用，需要 Master 启用 Agent 服务", nil)
	}
	if node.Status != model.NodeStatusOnline {
		return nil, apperror.BadRequest("NODE_OFFLINE", "节点当前不在线，无法浏览其目录", nil)
	}
	if strings.TrimSpace(path) == "" {
		path = "/"
	}
	cmdID, err := s.agentRPC.EnqueueCommand(ctx, node.ID, model.AgentCommandTypeListDir, map[string]any{"path": path})
	if err != nil {
		return nil, apperror.Internal("AGENT_COMMAND_ENQUEUE_FAILED", "下发目录浏览命令失败", err)
	}
	cmd, err := s.agentRPC.WaitForCommandResult(ctx, cmdID, agentReadTimeout)
	if err != nil {
		return nil, err
	}
	if cmd.Status != model.AgentCommandStatusSucceeded {
		msg := cmd.ErrorMessage
		if msg == "" {
			msg = fmt.Sprintf("command status: %s", cmd.Status)
		}
		return nil, apperror.BadRequest("NODE_FS_READ_ERROR", fmt.Sprintf("远程目录浏览失败: %s", msg), nil)
	}
	var result struct {
		Entries []DirEntry `json:"entries"`
	}
	if err := json.Unmarshal([]byte(cmd.Result), &result); err != nil {
		return nil, apperror.Internal("AGENT_RESULT_INVALID", "Agent 返回结果格式错误", err)
	}
	return result.Entries, nil
}

// detectLocalIP 获取本机第一个非回环 IPv4 地址。
func detectLocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok && !ipNet.IP.IsLoopback() {
			if ipNet.IP.To4() != nil {
				return ipNet.IP.String()
			}
		}
	}
	return ""
}

// NodeCreateResult 批量创建结果。注意：不暴露 agent token，token 获取走 install-token 流程。
type NodeCreateResult struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// BatchCreate 批量创建远程节点。
// 校验：1-50 项、每项 1-128 字符、批次内去重、与已有节点名去重。
// 返回 NodeCreateResult 列表（不含 token，调用方应再调 install-tokens 接口）。
func (s *NodeService) BatchCreate(ctx context.Context, names []string) ([]NodeCreateResult, error) {
	cleaned, err := validateBatchNames(names)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	existingSet := make(map[string]bool, len(existing))
	for _, n := range existing {
		existingSet[n.Name] = true
	}
	for _, name := range cleaned {
		if existingSet[name] {
			return nil, apperror.BadRequest("NODE_DUPLICATE_NAME",
				fmt.Sprintf("节点名「%s」已存在", name), nil)
		}
	}

	// 预先构造所有 Node，token 生成在事务外完成（纯内存操作，失败不会影响 DB 状态）
	nodes := make([]*model.Node, 0, len(cleaned))
	now := time.Now().UTC()
	for _, name := range cleaned {
		tok, err := generateToken()
		if err != nil {
			return nil, fmt.Errorf("generate token: %w", err)
		}
		nodes = append(nodes, &model.Node{
			Name:     name,
			Token:    tok,
			Status:   model.NodeStatusOffline,
			IsLocal:  false,
			LastSeen: now,
		})
	}
	// 事务内批量创建：任一失败整体回滚
	if err := s.repo.BatchCreate(ctx, nodes); err != nil {
		return nil, err
	}
	results := make([]NodeCreateResult, 0, len(nodes))
	for _, n := range nodes {
		results = append(results, NodeCreateResult{ID: n.ID, Name: n.Name})
	}
	return results, nil
}

// RotateToken 轮换指定节点的 agent token。
// 常规轮换保留 24 小时过渡期，紧急轮换时下一次认证只接受新令牌。
func (s *NodeService) RotateToken(ctx context.Context, id uint, revokePrevious bool) (string, error) {
	node, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return "", err
	}
	if node == nil {
		return "", apperror.New(http.StatusNotFound, "NODE_NOT_FOUND", "节点不存在", nil)
	}
	if node.IsLocal {
		return "", apperror.BadRequest("NODE_ROTATE_LOCAL", "本机节点无需轮换 Token", nil)
	}
	newTok, err := generateToken()
	if err != nil {
		return "", fmt.Errorf("generate: %w", err)
	}
	var expires time.Time
	if !revokePrevious {
		expires = time.Now().UTC().Add(24 * time.Hour)
	}
	ok, err := s.repo.RotateToken(ctx, id, node.Token, newTok, expires)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", apperror.Conflict("NODE_CHANGED", "节点已删除或令牌已轮换，请刷新后重试", nil)
	}
	return newTok, nil
}

func validateNodeName(name string) error {
	if name == "" {
		return apperror.BadRequest("NODE_INVALID", "节点名称不能为空", nil)
	}
	if utf8.RuneCountInString(name) > 128 {
		return apperror.BadRequest("NODE_NAME_TOO_LONG", "节点名称不能超过 128 个字符", nil)
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return apperror.BadRequest("NODE_INVALID", "节点名称不能包含换行或控制字符", nil)
		}
	}
	return nil
}

// validateBatchNames 校验并去重批次内名称（空白行忽略）。
func validateBatchNames(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, apperror.BadRequest("NODE_BATCH_EMPTY", "节点名列表不能为空", nil)
	}
	if len(names) > 50 {
		return nil, apperror.BadRequest("NODE_BATCH_TOO_MANY", "单次最多创建 50 个节点", nil)
	}
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if err := validateNodeName(name); err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, apperror.BadRequest("NODE_DUPLICATE_NAME",
				fmt.Sprintf("批次内重复节点名「%s」", name), nil)
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, apperror.BadRequest("NODE_BATCH_EMPTY", "去除空白后列表为空", nil)
	}
	return out, nil
}

func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
