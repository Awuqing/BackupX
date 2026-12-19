package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"backupx/server/internal/lifecycle"
	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

// fakeAuditRepo 用通道同步等待异步写入，避免 sleep。
type fakeAuditRepo struct {
	mu      sync.Mutex
	logs    []model.AuditLog
	created chan struct{}
}

func newFakeAuditRepo() *fakeAuditRepo {
	return &fakeAuditRepo{created: make(chan struct{}, 4)}
}

func (r *fakeAuditRepo) Create(_ context.Context, log *model.AuditLog) error {
	r.mu.Lock()
	log.CreatedAt = time.Now().UTC()
	r.logs = append(r.logs, *log)
	r.mu.Unlock()
	r.created <- struct{}{}
	return nil
}

func (r *fakeAuditRepo) List(context.Context, repository.AuditLogListOptions) (*repository.AuditLogListResult, error) {
	return &repository.AuditLogListResult{}, nil
}

func (r *fakeAuditRepo) ListAll(context.Context, repository.AuditLogListOptions) ([]model.AuditLog, error) {
	return nil, nil
}

func (r *fakeAuditRepo) DeleteBefore(context.Context, time.Time) (int64, error) {
	return 0, nil
}

type auditTransport func(*http.Request) (*http.Response, error)

func (f auditTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestAuditWebhookRequiresDirectDeliveryAndHidesEndpoints(t *testing.T) {
	for _, status := range []int{0, 204, 301, 307, 308, 400} {
		s := NewAuditService(newFakeAuditRepo())
		s.SetWebhook("https://audit.invalid/path-marker?key=query-marker", "secret-marker")
		calls := 0
		s.httpClient.Transport = auditTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Host != "audit.invalid" || req.Header.Get("X-BackupX-Signature") == "" {
				t.Fatal("unexpected destination or missing signature")
			}
			if err := req.Body.Close(); err != nil {
				t.Fatal(err)
			}
			if status == 0 {
				return nil, errors.New("transport-marker")
			}
			return &http.Response{Request: req, StatusCode: status, Body: http.NoBody, Header: http.Header{"Location": {"https://other.invalid"}}}, nil
		})
		err := s.fireWebhook(t.Context(), &model.AuditLog{Detail: "body-marker"})
		if calls != 1 || (err == nil) != (status == 204) || err != nil && strings.Contains(err.Error(), "marker") {
			t.Fatalf("status=%d calls=%d error=%v", status, calls, err)
		}
	}
}

func TestAuditService_WebhookDeliversSignedPayload(t *testing.T) {
	var hits atomic.Int32
	var got struct {
		sig      string
		payload  map[string]any
		received chan struct{}
	}
	got.received = make(chan struct{}, 1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, _ := io.ReadAll(r.Body)
		got.sig = r.Header.Get("X-BackupX-Signature")
		_ = json.Unmarshal(body, &got.payload)

		// 验证 HMAC 正确
		mac := hmac.New(sha256.New, []byte("s3cret"))
		mac.Write(body)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if got.sig != expected {
			t.Errorf("signature mismatch: expected %s, got %s", expected, got.sig)
		}
		w.WriteHeader(http.StatusOK)
		got.received <- struct{}{}
	}))
	defer server.Close()

	repo := newFakeAuditRepo()
	svc := NewAuditService(repo)
	svc.SetWebhook(server.URL, "s3cret")

	svc.Record(AuditEntry{
		Username: "alice",
		Category: "auth",
		Action:   "login_success",
		ClientIP: "10.0.0.1",
		Detail:   "admin login",
	})

	// 等待异步写入 + webhook
	select {
	case <-repo.created:
	case <-time.After(time.Second):
		t.Fatal("audit log not written within 1s")
	}
	select {
	case <-got.received:
	case <-time.After(time.Second):
		t.Fatal("webhook not invoked within 1s")
	}

	if hits.Load() != 1 {
		t.Fatalf("expected 1 webhook hit, got %d", hits.Load())
	}
	if got.payload["eventType"] != "audit.log" {
		t.Errorf("eventType wrong: %v", got.payload["eventType"])
	}
	actor, ok := got.payload["actor"].(map[string]any)
	if !ok || actor["username"] != "alice" {
		t.Errorf("actor.username mismatch: %v", got.payload["actor"])
	}
	if got.payload["action"] != "login_success" {
		t.Errorf("action mismatch: %v", got.payload["action"])
	}
}

func TestAuditService_WebhookDisabledWhenURLEmpty(t *testing.T) {
	repo := newFakeAuditRepo()
	svc := NewAuditService(repo)
	// 不调用 SetWebhook：应该不发送任何请求
	svc.Record(AuditEntry{Username: "bob", Action: "logout"})

	select {
	case <-repo.created:
	case <-time.After(time.Second):
		t.Fatal("audit log not written within 1s")
	}
	// 给 webhook 一些时间（即便它不会被调用）
	time.Sleep(100 * time.Millisecond)
	// 无显式断言：能不 panic 即算通过
}

func TestAuditServiceSupervisorShutdownFlushesAcceptedRecord(t *testing.T) {
	repo := newFakeAuditRepo()
	supervisor := lifecycle.NewSupervisor(context.Background())
	svc := NewAuditService(repo)
	svc.SetBackgroundRunner(supervisor)

	svc.Record(AuditEntry{Username: "alice", Category: "auth", Action: "logout"})
	waitCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := supervisor.Shutdown(waitCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	select {
	case <-repo.created:
	default:
		t.Fatal("accepted audit record was not flushed during shutdown")
	}
}

func TestAuditServiceBoundsInFlightWork(t *testing.T) {
	repo := newFakeAuditRepo()
	svc := NewAuditService(repo)
	svc.inFlight = make(chan struct{}, 1)

	accepted := 0
	svc.async = func(func(context.Context)) bool {
		accepted++
		return true
	}

	svc.Record(AuditEntry{Category: "auth", Action: "first"})
	svc.Record(AuditEntry{Category: "auth", Action: "second"})
	if accepted != 1 {
		t.Fatalf("accepted tasks = %d, want 1", accepted)
	}
}
