package http

import (
	"fmt"
	stdhttp "net/http"
	"strconv"

	"backupx/server/internal/apperror"
	"backupx/server/internal/installscript"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

type NodeHandler struct {
	service         *service.NodeService
	auditService    *service.AuditService
	installTokenSvc *service.InstallTokenService
	userRepo        repository.UserRepository
	externalURL     string
}

// NewNodeHandler 构造 handler。
// userRepo 用于把 JWT subject（用户名）解析为 user.ID，填入 install_token.created_by_id 做审计追溯；
// 传 nil 时 created_by_id 记为 0（仍可用，不阻断）。
func NewNodeHandler(
	nodeService *service.NodeService,
	auditService *service.AuditService,
	installTokenSvc *service.InstallTokenService,
	userRepo repository.UserRepository,
	externalURL string,
) *NodeHandler {
	return &NodeHandler{
		service:         nodeService,
		auditService:    auditService,
		installTokenSvc: installTokenSvc,
		userRepo:        userRepo,
		externalURL:     externalURL,
	}
}

// resolveCurrentUserID 从 JWT subject 解析出 user.ID，失败返回 0。
func (h *NodeHandler) resolveCurrentUserID(c *gin.Context) uint {
	if h.userRepo == nil {
		return 0
	}
	subjectValue, ok := c.Get(contextUserSubjectKey)
	if !ok {
		return 0
	}
	subject, err := service.SubjectFromContextValue(subjectValue)
	if err != nil || subject == "" {
		return 0
	}
	user, err := h.userRepo.FindByUsername(c.Request.Context(), subject)
	if err != nil || user == nil {
		return 0
	}
	return user.ID
}

func (h *NodeHandler) List(c *gin.Context) {
	items, err := h.service.List(c.Request.Context())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, items)
}

func (h *NodeHandler) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.Error(c, err)
		return
	}
	item, err := h.service.Get(c.Request.Context(), uint(id))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, item)
}

func (h *NodeHandler) Create(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var input service.NodeCreateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(stdhttp.StatusBadRequest, gin.H{"code": "INVALID_INPUT", "message": err.Error()})
		return
	}
	token, err := h.service.Create(c.Request.Context(), input)
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "node", "create", "node", "", input.Name,
		fmt.Sprintf("创建远程节点「%s」", input.Name))
	response.Success(c, gin.H{"token": token})
}

func nodeRemovalID(c *gin.Context) (uint, bool) {
	c.Header("Cache-Control", "no-store")
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 {
		response.Error(c, apperror.BadRequest("NODE_ID_INVALID", "节点编号无效", nil))
		return 0, false
	}
	return uint(id), true
}

func (h *NodeHandler) PreviewRemoval(c *gin.Context) {
	id, ok := nodeRemovalID(c)
	if !ok {
		return
	}
	preview, err := h.service.References(c.Request.Context(), id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, preview)
}

func (h *NodeHandler) Delete(c *gin.Context) {
	id, ok := nodeRemovalID(c)
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), id, c.Query("expectedName")); err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "node", "delete", "node", fmt.Sprintf("%d", id), "",
		fmt.Sprintf("删除节点 (ID: %d)", id))
	response.Success(c, nil)
}

func (h *NodeHandler) ListDirectory(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.Error(c, err)
		return
	}
	path := c.DefaultQuery("path", "/")
	entries, err := h.service.ListDirectory(c.Request.Context(), uint(id), path)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, entries)
}

func (h *NodeHandler) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.Error(c, err)
		return
	}
	var input service.NodeUpdateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(stdhttp.StatusBadRequest, gin.H{"code": "INVALID_INPUT", "message": err.Error()})
		return
	}
	item, err := h.service.Update(c.Request.Context(), uint(id), input)
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "node", "update", "node", fmt.Sprintf("%d", id), item.Name,
		fmt.Sprintf("更新节点「%s」(ID: %d)", item.Name, id))
	response.Success(c, item)
}

func (h *NodeHandler) Heartbeat(c *gin.Context) {
	var input struct {
		Token        string `json:"token" binding:"required"`
		Hostname     string `json:"hostname"`
		IPAddress    string `json:"ipAddress"`
		AgentVersion string `json:"agentVersion"`
		OS           string `json:"os"`
		Arch         string `json:"arch"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(stdhttp.StatusBadRequest, gin.H{"code": "INVALID_INPUT", "message": err.Error()})
		return
	}
	if err := h.service.Heartbeat(c.Request.Context(), input.Token, input.Hostname, input.IPAddress, input.AgentVersion, input.OS, input.Arch); err != nil {
		response.Error(c, err)
		return
	}
	response.Success(c, gin.H{"status": "ok"})
}

// BatchCreate 批量创建远程节点。
func (h *NodeHandler) BatchCreate(c *gin.Context) {
	var input struct {
		Names []string `json:"names" binding:"required"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(stdhttp.StatusBadRequest, gin.H{"code": "INVALID_INPUT", "message": err.Error()})
		return
	}
	results, err := h.service.BatchCreate(c.Request.Context(), input.Names)
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "node", "batch_create", "node", "",
		fmt.Sprintf("%d", len(results)), fmt.Sprintf("批量创建 %d 个节点", len(results)))
	response.Success(c, results)
}

// RotateToken 轮换节点的 agent token。
func (h *NodeHandler) RotateToken(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.Error(c, err)
		return
	}
	revoke := c.DefaultQuery("revokePrevious", "false")
	if revoke != "true" && revoke != "false" {
		response.Error(c, apperror.BadRequest("INVALID_INPUT", "revokePrevious 必须为 true 或 false", nil))
		return
	}
	tok, err := h.service.RotateToken(c.Request.Context(), uint(id), revoke == "true")
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "node", "rotate_token", "node",
		fmt.Sprintf("%d", id), "",
		fmt.Sprintf("轮换节点 Token (ID: %d, revokePrevious=%s)", id, revoke))
	c.Header("Cache-Control", "no-store")
	response.Success(c, gin.H{"newToken": tok, "previousRevoked": revoke == "true"})
}

// CreateInstallToken 生成一次性安装令牌。
func (h *NodeHandler) CreateInstallToken(c *gin.Context) {
	if h.installTokenSvc == nil {
		response.Error(c, apperror.New(stdhttp.StatusServiceUnavailable,
			"INSTALL_TOKEN_DISABLED", "一键部署未启用", nil))
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		response.Error(c, err)
		return
	}
	var input struct {
		Mode            string `json:"mode"`
		Arch            string `json:"arch"`
		AgentVersion    string `json:"agentVersion"`
		DownloadSrc     string `json:"downloadSrc"`
		TTLSeconds      int    `json:"ttlSeconds"`
		IncludeEmbedded *bool  `json:"includeEmbedded"`
		AgentMasterURL  string `json:"agentMasterUrl"`
		ProxyURL        string `json:"proxyUrl"`
		CACertFile      string `json:"caCertFile"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(stdhttp.StatusBadRequest, gin.H{"code": "INVALID_INPUT", "message": err.Error()})
		return
	}
	// 默认值
	if input.Mode == "" {
		input.Mode = "systemd"
	}
	if input.Arch == "" {
		input.Arch = "auto"
	}
	if input.DownloadSrc == "" {
		input.DownloadSrc = "github"
	}
	if input.TTLSeconds == 0 {
		input.TTLSeconds = 900
	}

	out, err := h.installTokenSvc.CreateCommand(c.Request.Context(), service.InstallCommandInput{
		InstallTokenInput: service.InstallTokenInput{
			NodeID:         uint(id),
			Mode:           input.Mode,
			Arch:           input.Arch,
			AgentVersion:   input.AgentVersion,
			DownloadSrc:    input.DownloadSrc,
			TTLSeconds:     input.TTLSeconds,
			CreatedByID:    h.resolveCurrentUserID(c),
			AgentMasterURL: input.AgentMasterURL,
			ProxyURL:       input.ProxyURL,
			CACertFile:     input.CACertFile,
		},
		MasterURL: resolveMasterURL(c, h.externalURL),
	})
	if err != nil {
		response.Error(c, err)
		return
	}
	recordAudit(c, h.auditService, "install_token", "create", "node",
		fmt.Sprintf("%d", id), out.Node.Name,
		fmt.Sprintf("生成 %s/%s install token TTL=%ds", input.Mode, input.Arch, input.TTLSeconds))

	// 使用 /api/install/... 而非 /install/... —— 让反向代理的 /api/ 转发规则
	// 自动接管，避免 SPA fallback 把请求当成前端路由返回 index.html（issue #46）。
	// 同时返回 /install/... 备用地址，兼容会剥离 /api 前缀的外层反向代理。
	// scriptBase64 让前端可以生成不依赖公开下载路径的嵌入式命令，解决 Lucky 等代理
	// 把 /api/install/* 也 fallback 到 index.html 的场景。
	body := gin.H{
		"installToken":       out.Token,
		"expiresAt":          out.ExpiresAt,
		"url":                out.URL,
		"fallbackUrl":        out.FallbackURL,
		"composeUrl":         out.ComposeURL,
		"fallbackComposeUrl": out.FallbackComposeURL,
	}
	// 旧版调用方依赖此字段。控制台默认只请求短期链接，避免下发完整节点凭据。
	if input.IncludeEmbedded == nil || *input.IncludeEmbedded {
		body["scriptBase64"] = out.ScriptBase64
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, body)
}

// PreviewScript 预览安装脚本（token 字段用 <AGENT_TOKEN> 占位，不消费 install token）。
// 用于 UI Step 3 展开"脚本预览"。
func (h *NodeHandler) PreviewScript(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	mode := c.DefaultQuery("mode", "systemd")
	arch := c.DefaultQuery("arch", "auto")
	ver := c.Query("agentVersion")
	if ver == "" {
		c.JSON(stdhttp.StatusBadRequest, gin.H{"code": "INVALID_INPUT", "message": "agentVersion required"})
		return
	}
	src := c.DefaultQuery("downloadSrc", "github")
	agentMasterURL := c.Query("agentMasterUrl")
	if agentMasterURL == "" {
		agentMasterURL = resolveMasterURL(c, h.externalURL)
	}
	ctx := installscript.Context{
		MasterURL:     agentMasterURL,
		AgentToken:    "<AGENT_TOKEN>",
		AgentVersion:  ver,
		Mode:          mode,
		Arch:          arch,
		DownloadBase:  installscript.DownloadBaseFor(src),
		InstallPrefix: "/opt/backupx-agent",
		ProxyURL:      c.Query("proxyUrl"),
		CACertFile:    c.Query("caCertFile"),
	}
	script, err := installscript.RenderScript(ctx)
	if err != nil {
		response.Error(c, apperror.BadRequest("INSTALL_TOKEN_INVALID", "Agent 连接配置无效", err))
		return
	}
	c.Data(stdhttp.StatusOK, "text/x-shellscript; charset=utf-8", []byte(script))
}
