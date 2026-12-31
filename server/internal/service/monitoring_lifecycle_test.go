package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/config"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSystemReleaseSelectionAndUnavailableService(t *testing.T) {
	var cfg config.Config
	cfg.Database.Path = filepath.Join(t.TempDir(), "backupx.db")
	cfg.Server.Mode = "test"
	svc := NewSystemService(cfg, "v1.2.0", time.Now().UTC().Add(-time.Hour))
	info := svc.GetInfo(t.Context())
	if info.Mode != "test" || info.UptimeSeconds < 3600 || info.DatabasePath != cfg.Database.Path || info.Version != "v1.2.0" {
		t.Fatalf("unexpected system info: %+v", info)
	}
	// 仅在串行测试期间替换默认传输，不向 GitHub 发请求。
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	release := fmt.Sprintf(`{"tag_name":"v1.3.0","html_url":"https://example.invalid/release","assets":[{"name":"checksums.txt","browser_download_url":"wrong"},{"name":"backupx-%s-%s.tar.gz","browser_download_url":"platform"}]}`, runtime.GOOS, runtime.GOARCH)
	for _, test := range []struct {
		code int
		body string
		ok   bool
	}{{200, release, true}, {200, "{", false}, {503, "", false}, {0, "", false}} {
		http.DefaultTransport = releaseTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != githubRepoAPI || r.Header.Get("User-Agent") != "BackupX/v1.2.0" {
				t.Errorf("unexpected update request: %s", r.URL)
			}
			if test.code == 0 {
				return nil, errors.New("offline")
			}
			return &http.Response{StatusCode: test.code, Body: io.NopCloser(strings.NewReader(test.body)), Header: make(http.Header)}, nil
		})
		result, err := svc.CheckUpdate(t.Context())
		if test.ok {
			if err != nil || !result.Comparable || !result.HasUpdate || result.DownloadURL != "platform" || result.LatestVersion != "v1.3.0" {
				t.Fatalf("release: %+v %v", result, err)
			}
		} else if err == nil || result.CurrentVersion != "v1.2.0" || result.HasUpdate {
			t.Fatalf("failed check: %+v %v", result, err)
		}
	}
}

type versionInventory struct {
	repository.NodeRepository
	items []model.Node
}

func (s *versionInventory) List(context.Context) ([]model.Node, error) { return s.items, nil }

func TestClusterVersionNotificationClearsOnUpgradeAndRemoval(t *testing.T) {
	repo := &versionInventory{items: []model.Node{{ID: 1, IsLocal: true, AgentVer: "1.0.0"}, {ID: 2}, {ID: 3, Name: "edge", AgentVer: "1.0.0"}}}
	monitor := NewClusterVersionMonitor(repo, "2.3.0")
	events := NewEventBroadcaster()
	ch, cancel := events.Subscribe(4)
	defer cancel()
	monitor.SetEventDispatcher(events)
	scan := func() { monitor.scan(t.Context(), time.Hour) }
	scan()
	scan()
	if len(ch) != 1 {
		t.Fatalf("expected one alert, got %d", len(ch))
	}
	if event := <-ch; event.Type != model.NotificationEventAgentOutdated || event.Fields["nodeId"] != uint(3) {
		t.Fatalf("unexpected event: %+v", event)
	}
	repo.items[2].AgentVer = "2.3.0"
	scan()
	repo.items[2].AgentVer = "2.0.0"
	scan()
	if len(ch) != 1 {
		t.Fatal("version regression did not re-arm alert")
	}
	repo.items = nil
	scan()
	if len(monitor.notified) != 0 {
		t.Fatal("removed node retained stale alert suppression")
	}
}
