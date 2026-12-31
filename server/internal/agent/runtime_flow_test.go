package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"backupx/server/internal/storage"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// Exercise the actual MasterClient serialization without opening a listener.
type flowTransport func(*http.Request) (*http.Response, error)

func (f flowTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	return f(r)
}

func flowReply(status int, data any) (*http.Response, error) {
	body, err := json.Marshal(map[string]any{"data": data})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
}

func flowAgent(t *testing.T, transport flowTransport) *Agent {
	t.Helper()
	a, err := New(&Config{Master: "https://master.invalid", Token: "fixture", TempDir: t.TempDir(), PollInterval: "5ms", HeartbeatInterval: "5ms"}, "v-test")
	if err != nil {
		t.Fatal(err)
	}
	a.client.httpClient.Transport = transport
	return a
}

func TestAgentRunHandshakesPollsAndStops(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var beats, polls atomic.Int32
	a := flowAgent(t, func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.Header.Get("X-Agent-Token") != "fixture" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/api/agent/heartbeat":
			var req HeartbeatRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AgentVersion != "v-test" || req.OS != runtime.GOOS || req.Arch != runtime.GOARCH {
				t.Errorf("metadata: %+v %v", req, err)
			}
			n := beats.Add(1)
			if n == 2 {
				return flowReply(503, nil)
			}
			if n >= 3 && polls.Load() >= 2 {
				cancel()
			}
			return flowReply(200, HeartbeatResponse{NodeID: 7, Status: "ok"})
		case "/api/agent/commands/poll":
			if beats.Load() == 0 {
				t.Error("polled before initial heartbeat")
			}
			if polls.Add(1) == 1 {
				return flowReply(503, nil)
			}
			return flowReply(200, PollCommandResponse{})
		default:
			return nil, fmt.Errorf("unexpected request %s", r.URL.Path)
		}
	})
	core, logs := observer.New(zap.WarnLevel)
	logger := zap.New(core)
	a.SetLogger(logger)
	a.SetLogger(nil)
	if a.logger != logger || a.executor.logger != logger {
		t.Fatal("runtime and executor should share logger")
	}
	if err := a.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("loop did not stop on cancellation: %v", err)
	}
	if logs.FilterMessage("poll agent command failed").Len() == 0 || logs.FilterMessage("agent heartbeat failed").Len() == 0 {
		t.Fatal("transient heartbeat/poll failures must be logged and retried")
	}
	if err := a.Run(ctx); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Fatalf("double start: %v", err)
	}
}

func TestAgentStartupRejectsInvalidConfiguration(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty")
	if err := os.WriteFile(empty, []byte("   "), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mutate func(*Config)
		want   string
	}{
		{func(c *Config) { c.Master = "" }, "master url"},
		{func(c *Config) { c.Token = "" }, "token is required"},
		{func(c *Config) { c.Token = ""; c.TokenFile = empty }, "file is empty"},
		{func(c *Config) { c.Token = ""; c.TokenFile = filepath.Join(root, "missing") }, "read agent token file"},
		{func(c *Config) { c.CACertFile = filepath.Join(root, "ca.pem") }, "read CA certificate"},
		{func(c *Config) { c.CACertFile = empty }, "valid PEM"},
		{func(c *Config) { c.ProxyURL = "relative-path" }, "absolute URL"},
		{func(c *Config) { c.ProxyURL = "http://proxy.invalid/path" }, "must not contain a path"},
		{func(c *Config) { c.PollInterval = "0s" }, "positive duration"},
	} {
		c := Config{Master: "https://master.invalid", Token: "fixture", PollInterval: "1s", HeartbeatInterval: "4s"}
		tc.mutate(&c)
		if a, err := New(&c, "test"); a != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("want %q got %v", tc.want, err)
		}
	}
	if parseDuration(" ", time.Hour) != time.Hour || parseDuration("bad", time.Minute) != time.Minute || parseDuration("2s", time.Minute) != 2*time.Second {
		t.Fatal("interval fallback changed")
	}
	attempts := 0
	a := flowAgent(t, func(r *http.Request) (*http.Response, error) { attempts++; return flowReply(503, nil) })
	if err := a.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "initial heartbeat failed") || attempts != 1 {
		t.Fatalf("handshake failure: err=%v attempts=%d", err, attempts)
	}
}

type commandReport struct {
	Success      bool
	ErrorMessage string
	Result       json.RawMessage
}

func pollCommandFixture(t *testing.T, kind string, payload any, other flowTransport) commandReport {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var reports []commandReport
	a := flowAgent(t, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/agent/commands/poll":
			return flowReply(200, PollCommandResponse{Command: &CommandPayload{ID: 19, Type: kind, Payload: raw}})
		case "/api/agent/commands/19/result":
			var report commandReport
			if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
				t.Fatal(err)
			}
			reports = append(reports, report)
			return flowReply(200, nil)
		default:
			if other == nil {
				t.Fatalf("unexpected call %s", r.URL.Path)
			}
			return other(r)
		}
	})
	a.pollAndHandleOnce(t.Context())
	if len(reports) != 1 {
		t.Fatalf("%s: expected one command result, got %d", kind, len(reports))
	}
	return reports[0]
}

func TestAgentCommandDispatchFailures(t *testing.T) {
	for _, kind := range []string{"run_task", "restore_record", "list_dir", "discover_db", "delete_storage_object"} {
		report := pollCommandFixture(t, kind, "invalid", nil)
		if report.Success || !strings.Contains(report.ErrorMessage, "invalid payload:") || report.Result != nil {
			t.Errorf("%s accepted invalid command: %+v", kind, report)
		}
	}
	for _, tc := range []struct {
		kind    string
		payload any
		want    string
	}{
		{"unknown", nil, "unknown command type"},
		{"restore_record", map[string]any{}, "restoreRecordId is required"},
		{"discover_db", map[string]string{"type": "unsupported"}, "不支持"},
		{"list_dir", map[string]string{"path": filepath.Join(t.TempDir(), "missing")}, "read dir"},
		{"delete_storage_object", map[string]string{"storagePath": " "}, "storagePath is required"},
		{"delete_storage_object", map[string]string{"storagePath": "old.tar", "targetType": "missing"}, "delete object:"},
	} {
		report := pollCommandFixture(t, tc.kind, tc.payload, nil)
		if report.Success || !strings.Contains(report.ErrorMessage, tc.want) {
			t.Errorf("%s report %+v", tc.kind, report)
		}
	}
	for _, tc := range []struct {
		kind         string
		payload      map[string]uint
		spec, record string
	}{
		{"run_task", map[string]uint{"taskId": 3, "recordId": 4}, "/api/agent/tasks/3", "/api/agent/records/4"},
		{"restore_record", map[string]uint{"restoreRecordId": 5}, "/api/agent/restores/5/spec", "/api/agent/restores/5"},
	} {
		var failed RecordUpdate
		report := pollCommandFixture(t, tc.kind, tc.payload, func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case tc.spec:
				return flowReply(503, nil)
			case tc.record:
				if err := json.NewDecoder(r.Body).Decode(&failed); err != nil {
					t.Fatal(err)
				}
				return flowReply(200, nil)
			default:
				t.Fatalf("unexpected call: %s", r.URL.Path)
			}
			return nil, nil
		})
		if report.Success || !strings.Contains(report.ErrorMessage, "503") || failed.Status != "failed" || !strings.Contains(failed.ErrorMessage, "503") {
			t.Fatalf("%s missing failure reports: %+v %+v", tc.kind, report, failed)
		}
	}
}

func TestAgentListAndDeleteLocalArtifact(t *testing.T) {
	dir := t.TempDir()
	key := "old.tar"
	if err := os.WriteFile(filepath.Join(dir, key), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	list := pollCommandFixture(t, "list_dir", map[string]string{"path": dir}, nil)
	var data struct{ Entries []DirEntry }
	if err := json.Unmarshal(list.Result, &data); err != nil || !list.Success || len(data.Entries) != 1 || data.Entries[0].Name != key || data.Entries[0].Size != 3 {
		t.Fatalf("listing %+v: %v", data, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.tar"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	deleted := pollCommandFixture(t, "delete_storage_object", map[string]any{"targetType": storage.TypeLocalDisk, "targetConfig": map[string]string{"basePath": dir}, "storagePath": key}, nil)
	if !deleted.Success || string(deleted.Result) != `{"deleted":true}` {
		t.Fatalf("delete result: %+v", deleted)
	}
	if _, err := os.Stat(filepath.Join(dir, key)); !os.IsNotExist(err) {
		t.Fatalf("still present: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "keep.tar")); err != nil || string(got) != "keep" {
		t.Fatalf("unrelated file changed: %q %v", got, err)
	}
}
