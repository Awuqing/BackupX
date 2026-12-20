package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/installscript"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

// InstallTokenService 负责一次性安装令牌的创建/消费/校验。
type InstallTokenService struct {
	repo       repository.AgentInstallTokenRepository
	nodeRepo   repository.NodeRepository
	background BackgroundRunner
}

func NewInstallTokenService(repo repository.AgentInstallTokenRepository, nodeRepo repository.NodeRepository) *InstallTokenService {
	return &InstallTokenService{repo: repo, nodeRepo: nodeRepo}
}

func (s *InstallTokenService) SetBackgroundRunner(runner BackgroundRunner) {
	s.background = runner
}

// InstallTokenInput 生成一次性安装令牌的输入。
type InstallTokenInput struct {
	NodeID         uint
	Mode           string
	Arch           string
	AgentVersion   string
	DownloadSrc    string
	TTLSeconds     int
	CreatedByID    uint
	AgentMasterURL string
	ProxyURL       string
	CACertFile     string
}

// InstallTokenOutput 生成结果。
type InstallTokenOutput struct {
	Token     string
	ExpiresAt time.Time
	Node      *model.Node
	Record    *model.AgentInstallToken
}

// InstallCommandInput 生成可展示安装命令所需的完整业务输入。
type InstallCommandInput struct {
	InstallTokenInput
	MasterURL string
}

// InstallCommandOutput 是 UI 生成安装命令所需的完整业务输出。
type InstallCommandOutput struct {
	Token              string
	ExpiresAt          time.Time
	Node               *model.Node
	Record             *model.AgentInstallToken
	URL                string
	FallbackURL        string
	ComposeURL         string
	FallbackComposeURL string
	ScriptBase64       string
}

// ConsumedInstallToken 消费成功后返回给 handler 的组合体。
type ConsumedInstallToken struct {
	Record *model.AgentInstallToken
	Node   *model.Node
}

// 校验与限流常量。
const (
	InstallTokenMinTTL     = 300   // 5 分钟
	InstallTokenMaxTTL     = 86400 // 24 小时
	InstallTokenRateWindow = 60 * time.Second
	InstallTokenRatePerWin = 5
)

var (
	validInstallModes   = map[string]bool{model.InstallModeSystemd: true, model.InstallModeDocker: true, model.InstallModeForeground: true}
	validInstallArches  = map[string]bool{model.InstallArchAmd64: true, model.InstallArchArm64: true, model.InstallArchAuto: true}
	validInstallSources = map[string]bool{model.InstallSourceGitHub: true, model.InstallSourceGhproxy: true}
)

// Create 生成一次性安装令牌。
func (s *InstallTokenService) Create(ctx context.Context, in InstallTokenInput) (*InstallTokenOutput, error) {
	if err := s.validate(in); err != nil {
		return nil, err
	}
	node, err := s.nodeRepo.FindByID(ctx, in.NodeID)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, apperror.New(404, "NODE_NOT_FOUND", "节点不存在", nil)
	}
	if node.IsLocal || node.Token == "" {
		return nil, apperror.BadRequest("INSTALL_NODE_INVALID", "仅可为已配置令牌的远程节点签发安装链接", nil)
	}

	since := time.Now().UTC().Add(-InstallTokenRateWindow)
	count, err := s.repo.CountCreatedSince(ctx, in.NodeID, since)
	if err != nil {
		return nil, err
	}
	if count >= InstallTokenRatePerWin {
		return nil, apperror.TooManyRequests("INSTALL_TOKEN_RATE_LIMITED",
			fmt.Sprintf("每 %d 秒最多生成 %d 次", int(InstallTokenRateWindow.Seconds()), InstallTokenRatePerWin), nil)
	}

	token, err := generateInstallToken()
	if err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}
	expiresAt := time.Now().UTC().Add(time.Duration(in.TTLSeconds) * time.Second)
	record := &model.AgentInstallToken{
		Token:          token,
		NodeID:         in.NodeID,
		NodeTokenHash:  installNodeTokenHash(node.Token),
		Mode:           in.Mode,
		Arch:           in.Arch,
		AgentVer:       in.AgentVersion,
		DownloadSrc:    in.DownloadSrc,
		AgentMasterURL: strings.TrimRight(strings.TrimSpace(in.AgentMasterURL), "/"),
		ProxyURL:       strings.TrimSpace(in.ProxyURL),
		CACertFile:     strings.TrimSpace(in.CACertFile),
		ExpiresAt:      expiresAt,
		CreatedByID:    in.CreatedByID,
	}
	if err := s.repo.Create(ctx, record); err != nil {
		return nil, err
	}
	return &InstallTokenOutput{Token: token, ExpiresAt: expiresAt, Node: node, Record: record}, nil
}

// CreateCommand 创建 install token，并返回 UI 展示安装命令所需的 URL 与嵌入式脚本。
func (s *InstallTokenService) CreateCommand(ctx context.Context, in InstallCommandInput) (*InstallCommandOutput, error) {
	masterURL := strings.TrimRight(strings.TrimSpace(in.MasterURL), "/")
	deliveryURL, parseErr := url.Parse(masterURL)
	if masterURL == "" || parseErr != nil || (deliveryURL.Scheme != "http" && deliveryURL.Scheme != "https") || deliveryURL.Host == "" || deliveryURL.User != nil || deliveryURL.RawQuery != "" || deliveryURL.Fragment != "" || strings.ContainsAny(masterURL, " \t\r\n\"'`$\\") {
		return nil, apperror.BadRequest("INSTALL_TOKEN_INVALID", "masterURL 必须是安全的完整 HTTP(S) 地址", parseErr)
	}
	agentMasterURL := strings.TrimRight(strings.TrimSpace(in.AgentMasterURL), "/")
	if agentMasterURL == "" {
		agentMasterURL = masterURL
	}
	in.AgentMasterURL = agentMasterURL
	if err := s.validate(in.InstallTokenInput); err != nil {
		return nil, err
	}
	node, err := s.nodeRepo.FindByID(ctx, in.NodeID)
	if err != nil {
		return nil, err
	}
	if node == nil {
		return nil, apperror.New(404, "NODE_NOT_FOUND", "节点不存在", nil)
	}
	if _, err := renderInstallCommandScript(masterURL, node, &model.AgentInstallToken{
		Mode:           in.Mode,
		Arch:           in.Arch,
		AgentVer:       in.AgentVersion,
		DownloadSrc:    in.DownloadSrc,
		AgentMasterURL: in.AgentMasterURL,
		ProxyURL:       in.ProxyURL,
		CACertFile:     in.CACertFile,
	}); err != nil {
		return nil, apperror.BadRequest("INSTALL_TOKEN_INVALID", "Agent 连接配置无效", err)
	}
	out, err := s.Create(ctx, in.InstallTokenInput)
	if err != nil {
		return nil, err
	}
	script, err := renderInstallCommandScript(masterURL, out.Node, out.Record)
	if err != nil {
		return nil, err
	}
	result := &InstallCommandOutput{
		Token:        out.Token,
		ExpiresAt:    out.ExpiresAt,
		Node:         out.Node,
		Record:       out.Record,
		URL:          agentMasterURL + "/api/install/" + out.Token,
		FallbackURL:  agentMasterURL + "/install/" + out.Token,
		ScriptBase64: base64.StdEncoding.EncodeToString([]byte(script)),
	}
	if out.Record.Mode == model.InstallModeDocker {
		result.ComposeURL = agentMasterURL + "/api/install/" + out.Token + "/compose.yml"
		result.FallbackComposeURL = agentMasterURL + "/install/" + out.Token + "/compose.yml"
	}
	return result, nil
}

func renderInstallCommandScript(masterURL string, node *model.Node, record *model.AgentInstallToken) (string, error) {
	agentMasterURL := strings.TrimRight(strings.TrimSpace(record.AgentMasterURL), "/")
	if agentMasterURL == "" {
		agentMasterURL = masterURL
	}
	return installscript.RenderScript(installscript.Context{
		MasterURL:     agentMasterURL,
		AgentToken:    node.Token,
		AgentVersion:  record.AgentVer,
		Mode:          record.Mode,
		Arch:          record.Arch,
		DownloadBase:  installscript.DownloadBaseFor(record.DownloadSrc),
		InstallPrefix: "/opt/backupx-agent",
		NodeID:        node.ID,
		ProxyURL:      record.ProxyURL,
		CACertFile:    record.CACertFile,
	})
}

// Consume 原子消费令牌。未命中/已过期/已消费均返回 (nil, nil)。
func (s *InstallTokenService) Consume(ctx context.Context, token string) (*ConsumedInstallToken, error) {
	if strings.TrimSpace(token) == "" {
		return nil, nil
	}
	record, err := s.repo.ConsumeByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	if record == nil {
		return nil, nil
	}
	node, err := s.boundNode(ctx, record)
	if err != nil || node == nil {
		return nil, err
	}
	return &ConsumedInstallToken{Record: record, Node: node}, nil
}

func installNodeTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// 消费之后再取凭据，并用同一份节点快照渲染脚本。轮换期间也不会把新令牌交给旧链接。
func (s *InstallTokenService) boundNode(ctx context.Context, record *model.AgentInstallToken) (*model.Node, error) {
	if record.NodeTokenHash == "" {
		return nil, nil
	}
	node, err := s.nodeRepo.FindByID(ctx, record.NodeID)
	if err != nil || node == nil {
		return nil, err
	}
	if node.IsLocal || node.Token == "" || record.NodeTokenHash != installNodeTokenHash(node.Token) {
		return nil, nil
	}
	return node, nil
}

// Peek 只读查询（不消费）且仅返回有效 token（未消费、未过期），供 compose 端点预检 Mode。
// 对已过期/已消费的 token 返回 (nil, nil)，与 Consume 语义保持一致，
// 避免 compose handler 误放行"僵尸 token"造成后续 Consume 必然失败的迷惑链路。
func (s *InstallTokenService) Peek(ctx context.Context, token string) (*model.AgentInstallToken, error) {
	if strings.TrimSpace(token) == "" {
		return nil, nil
	}
	record, err := s.repo.FindValidByToken(ctx, token)
	if err != nil || record == nil {
		return nil, err
	}
	if node, err := s.boundNode(ctx, record); err != nil || node == nil {
		return nil, err
	}
	return record, nil
}

// StartGC 启动后台 GC，按 interval 扫描并删 ExpiresAt < now-7d 的记录。
func (s *InstallTokenService) StartGC(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Hour
	}
	startBackgroundMonitor(s.background, ctx, func(runCtx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				_, _ = s.repo.DeleteExpiredBefore(runCtx, time.Now().UTC().Add(-7*24*time.Hour))
			}
		}
	})
}

func (s *InstallTokenService) validate(in InstallTokenInput) error {
	if in.NodeID == 0 {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID", "nodeId 必填", nil)
	}
	if !validInstallModes[in.Mode] {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID", "mode 非法", nil)
	}
	if !validInstallArches[in.Arch] {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID", "arch 非法", nil)
	}
	if !validInstallSources[in.DownloadSrc] {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID", "downloadSrc 非法", nil)
	}
	if err := validateInstallAgentVersion(in.AgentVersion); err != nil {
		return err
	}
	if in.TTLSeconds < InstallTokenMinTTL || in.TTLSeconds > InstallTokenMaxTTL {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID",
			fmt.Sprintf("ttlSeconds 需在 %d-%d", InstallTokenMinTTL, InstallTokenMaxTTL), nil)
	}
	if len(in.AgentMasterURL) > 2048 || len(in.ProxyURL) > 2048 || len(in.CACertFile) > 512 {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID", "连接配置过长", nil)
	}
	return nil
}

func validateInstallAgentVersion(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID", "agentVersion 必填", nil)
	}
	if len(v) > 64 {
		return apperror.BadRequest("INSTALL_TOKEN_INVALID", "agentVersion 不能超过 64 字符", nil)
	}
	for _, c := range v {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
		case c == '.' || c == '-' || c == '_' || c == '+':
		default:
			return apperror.BadRequest("INSTALL_TOKEN_INVALID", "agentVersion 包含非法字符", nil)
		}
	}
	return nil
}

func generateInstallToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
