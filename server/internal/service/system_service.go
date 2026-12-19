package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"backupx/server/internal/config"

	"github.com/coreos/go-semver/semver"
	"github.com/shirou/gopsutil/v4/disk"
)

type SystemInfo struct {
	Version       string `json:"version"`
	Mode          string `json:"mode"`
	StartedAt     string `json:"startedAt"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	DatabasePath  string `json:"databasePath"`
	DiskTotal     int64  `json:"diskTotal"`
	DiskFree      int64  `json:"diskFree"`
	DiskUsed      int64  `json:"diskUsed"`
}

type SystemService struct {
	cfg       config.Config
	version   string
	startedAt time.Time
}

func NewSystemService(cfg config.Config, version string, startedAt time.Time) *SystemService {
	return &SystemService{cfg: cfg, version: version, startedAt: startedAt}
}

// UpdateCheckResult 描述版本更新检查结果。
type UpdateCheckResult struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	Comparable     bool   `json:"comparable"`
	ReleaseURL     string `json:"releaseUrl,omitempty"`
	ReleaseNotes   string `json:"releaseNotes,omitempty"`
	PublishedAt    string `json:"publishedAt,omitempty"`
	DownloadURL    string `json:"downloadUrl,omitempty"`
	DockerImage    string `json:"dockerImage,omitempty"`
}

const githubRepoAPI = "https://api.github.com/repos/Awuqing/BackupX/releases/latest"

// CheckUpdate 从 GitHub Releases 检查是否有新版本。
func (s *SystemService) CheckUpdate(ctx context.Context) (*UpdateCheckResult, error) {
	result := &UpdateCheckResult{
		CurrentVersion: s.version,
		DockerImage:    "awuqing/backupx",
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubRepoAPI, nil)
	if err != nil {
		return result, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	req.Header.Set("User-Agent", "BackupX/"+s.version)

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return result, fmt.Errorf("fetch latest release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return result, fmt.Errorf("github api returned %d", resp.StatusCode)
	}

	var release struct {
		TagName   string `json:"tag_name"`
		HTMLURL   string `json:"html_url"`
		Body      string `json:"body"`
		Published string `json:"published_at"`
		Assets    []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return result, fmt.Errorf("decode release: %w", err)
	}

	result.LatestVersion = release.TagName
	result.ReleaseURL = release.HTMLURL
	result.ReleaseNotes = release.Body
	result.PublishedAt = release.Published

	result.HasUpdate, result.Comparable = compareReleases(s.version, release.TagName)

	// 匹配当前平台的下载链接
	goos := runtime.GOOS
	goarch := runtime.GOARCH
	suffix := fmt.Sprintf("%s-%s.tar.gz", goos, goarch)
	for _, asset := range release.Assets {
		if strings.HasSuffix(asset.Name, suffix) {
			result.DownloadURL = asset.BrowserDownloadURL
			break
		}
	}

	return result, nil
}

// make build 使用 git describe。标签后附带提交距离和哈希的构建不是该标签的预发布版。
var describeSuffix = regexp.MustCompile(`-[0-9]+-g[0-9a-f]+$`)

func compareReleases(current, latest string) (hasUpdate, comparable bool) {
	parse := func(tag string) (*semver.Version, error) {
		tag = strings.TrimPrefix(strings.TrimSpace(tag), "v")
		if strings.HasSuffix(tag, "-dirty") || describeSuffix.MatchString(tag) {
			return nil, fmt.Errorf("local build %s", tag)
		}
		if strings.Count(tag, ".") == 1 && !strings.ContainsAny(tag, "+-") {
			tag += ".0"
		}
		return semver.NewVersion(tag)
	}
	installed, err := parse(current)
	if err != nil {
		return false, false
	}
	released, err := parse(latest)
	if err != nil {
		return false, false
	}
	return installed.LessThan(*released), true
}

func (s *SystemService) GetInfo(_ context.Context) *SystemInfo {
	now := time.Now().UTC()
	info := &SystemInfo{
		Version:       s.version,
		Mode:          s.cfg.Server.Mode,
		StartedAt:     s.startedAt.Format(time.RFC3339),
		UptimeSeconds: int64(now.Sub(s.startedAt).Seconds()),
		DatabasePath:  s.cfg.Database.Path,
	}
	dir := filepath.Dir(s.cfg.Database.Path)
	if dir == "" {
		dir = "."
	}
	if stat, err := disk.Usage(dir); err == nil {
		info.DiskTotal = int64(stat.Total)
		info.DiskFree = int64(stat.Free)
		info.DiskUsed = int64(stat.Used)
	}
	return info
}
