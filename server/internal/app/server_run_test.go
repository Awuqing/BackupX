package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/config"
	"backupx/server/internal/lifecycle"
	"backupx/server/internal/model"
	"backupx/server/internal/scheduler"
	"go.uber.org/zap"
)

func runConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	return config.Config{
		Server:   config.ServerConfig{Host: "127.0.0.1", Mode: "test", WebRoot: filepath.Join(dir, "web")},
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "test.db")},
		Backup:   config.BackupConfig{TempDir: filepath.Join(dir, "tmp"), MaxConcurrent: 1},
		Security: config.SecurityConfig{JWTExpire: "1h"},
		Log:      config.LogConfig{Level: "error"},
	}
}

func TestRunServesReadinessUntilCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	app, err := New(ctx, runConfig(t), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	ready := make(chan string, 1)
	app.httpServer.BaseContext = func(listener net.Listener) context.Context {
		ready <- listener.Addr().String()
		return context.Background()
	}
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx) }()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatalf("stopped before listening: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	resp, err := client.Get("http://" + addr + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	var readiness struct{ Status, Version string }
	err = json.NewDecoder(resp.Body).Decode(&readiness)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || readiness.Status != "ready" || readiness.Version != "test" {
		t.Fatalf("probe: %+v %v", readiness, err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("graceful shutdown: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("shutdown did not complete")
	}
	if app.background.Context().Err() == nil || app.Logger() == nil {
		t.Fatal("expected workers stopped and logger available")
	}
}

func TestRunReportsStartupFailuresAndStopsWorkers(t *testing.T) {
	for _, stage := range []string{"serve http", "start scheduler"} {
		t.Run(stage, func(t *testing.T) {
			bg := lifecycle.NewSupervisor(t.Context())
			app := &Application{logger: zap.NewNop(), httpServer: &http.Server{Addr: "127.0.0.1:70000"}, background: bg}
			defer app.Close()
			if stage == "start scheduler" {
				app.scheduler = scheduler.NewService(unavailableSchedules{}, nil, nil)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			err := app.Run(ctx)
			if err == nil || !strings.Contains(err.Error(), stage) || bg.Context().Err() == nil {
				t.Fatalf("startup failure: %v, workers: %v", err, bg.Context().Err())
			}
			if stage == "start scheduler" && !errors.Is(err, context.Canceled) {
				t.Fatalf("lost cause: %v", err)
			}
		})
	}
}

type unavailableSchedules struct{ scheduler.TaskSource }

func (unavailableSchedules) ListSchedulable(context.Context) ([]model.BackupTask, error) {
	return nil, context.Canceled
}

func TestBootstrapRejectsUnusablePathsAndCancelledContext(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "existing-file")
	if err := os.WriteFile(blocker, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"init logger", "init database", "resolve security config"} {
		cfg := runConfig(t)
		ctx, cancel := context.WithCancel(t.Context())
		switch stage {
		case "init logger":
			cfg.Log.File = filepath.Join(blocker, "output.log")
		case "init database":
			cfg.Database.Path = filepath.Join(blocker, "db")
		default:
			cancel()
		}
		app, err := New(ctx, cfg, "test")
		cancel()
		if app != nil {
			app.Close()
			t.Fatal("unexpected successful startup")
		}
		if err == nil || !strings.Contains(err.Error(), stage) {
			t.Fatalf("expected %s failure, got %v", stage, err)
		}
	}
}
