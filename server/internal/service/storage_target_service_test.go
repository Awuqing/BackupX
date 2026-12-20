package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"backupx/server/internal/model"
	"backupx/server/internal/storage"
	storageRclone "backupx/server/internal/storage/rclone"
)

func TestStorageUpdateKeepsFavoriteAndResetsStaleTest(t *testing.T) {
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	ctx := context.Background()
	targets := NewStorageTargetService(svc.storageRepo, nil, storage.NewRegistry(storageRclone.NewLocalDiskFactory()), svc.cipher)
	if _, err := targets.ToggleStar(ctx, 1); err != nil {
		t.Fatal(err)
	}
	id := uint(1)
	if err := targets.TestConnection(ctx, StorageTargetTestInput{TargetID: &id}); err != nil {
		t.Fatal(err)
	}
	target, err := targets.Get(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	before, err := svc.storageRepo.FindByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	input := StorageTargetUpsertInput{Name: "renamed", Type: target.Type, Enabled: true, Config: target.Config}
	updated, err := targets.Update(ctx, 1, input)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Starred || updated.LastTestedAt == nil || updated.LastTestStatus != "success" {
		t.Fatal("renaming lost favorite or connection result")
	}
	if err := recheckWriteTarget(ctx, svc.storageRepo, before); err != nil {
		t.Fatalf("renaming changed the destination: %v", err)
	}
	input.Config["basePath"] = t.TempDir()
	updated, err = targets.Update(ctx, 1, input)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.Starred || updated.LastTestedAt != nil || updated.LastTestStatus != "unknown" || updated.LastTestMessage != "" {
		t.Fatal("connection result from old config retained")
	}
	if err := recheckWriteTarget(ctx, svc.storageRepo, before); err == nil {
		t.Fatal("changed path still matched the previous destination")
	}
}

func TestStorageTargetUsageCountsOnlyAssignedRecords(t *testing.T) {
	svc, _, records, _, _, _ := newAgentServicePoolTestHarness(t)
	ctx := context.Background()
	targets := NewStorageTargetService(svc.storageRepo, nil, storage.NewRegistry(storageRclone.NewLocalDiskFactory()), svc.cipher)
	targets.SetBackupRecordRepository(records)
	if err := records.Create(ctx, &model.BackupRecord{TaskID: 1, StorageTargetID: 1, Status: "success", FileSize: 4096, StartedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	usage, err := targets.GetUsage(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if usage.RecordCount != 2 || usage.TotalSize != 4096 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	count, size, err := records.TargetRecordUsage(ctx, 2)
	if err != nil || count != 0 || size != 0 {
		t.Fatalf("empty target: count=%d size=%d err=%v", count, size, err)
	}
}

func TestStorageTargetUsagePreservesRecordCountWhenProviderFails(t *testing.T) {
	svc, _, records, _, _, _ := newAgentServicePoolTestHarness(t)
	targets := NewStorageTargetService(svc.storageRepo, nil, storage.NewRegistry(), svc.cipher)
	targets.SetBackupRecordRepository(records)
	usage, err := targets.GetUsage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if usage.RecordCount != 1 || usage.DiskUsage != nil || usage.CapacityError == "" {
		t.Fatalf("capacity failure lost record usage: %+v", usage)
	}
}

func TestStorageTargetMinIOCapacityAndCredentials(t *testing.T) {
	svc, _, _, _, owner, _ := newAgentServicePoolTestHarness(t)
	var denied atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/minio/v2/metrics/cluster" || r.Header.Get("Authorization") != "Bearer monitoring-token" {
			t.Error("invalid monitoring request")
		}
		if denied.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if _, err := fmt.Fprint(w, "# TYPE minio_cluster_capacity_raw_total_bytes gauge\nminio_cluster_capacity_raw_total_bytes 1024\n# TYPE minio_cluster_capacity_raw_free_bytes gauge\nminio_cluster_capacity_raw_free_bytes 128\n"); err != nil {
			t.Errorf("write metrics: %v", err)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	target, err := svc.storageRepo.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	target.Type = storage.TypeS3
	target.ConfigCiphertext, err = svc.cipher.EncryptJSON(map[string]any{"endpoint": server.URL, "bucket": "backups", "accessKeyId": "backup-key", "secretAccessKey": "backup-secret", "minioCapacity": true, "minioMetricsToken": "monitoring-token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.storageRepo.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
	registry := storage.NewRegistry(storageRclone.NewS3Factory())
	targets := NewStorageTargetService(svc.storageRepo, nil, registry, svc.cipher)
	detail, err := targets.Get(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Config["minioMetricsToken"] != "********" {
		t.Fatal("monitoring token exposed in target details")
	}
	usage, err := targets.GetUsage(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if usage.DiskUsage == nil || *usage.DiskUsage.Total != 1024 || *usage.DiskUsage.Used != 896 || usage.DiskUsage.Scope != "minio_cluster" {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	warning := &minioCapacityWarningCapture{}
	var mu sync.Mutex
	targets.runCapacityCheckOnce(ctx, warning, &mu, map[uint]bool{})
	if warning.title != "BackupX MinIO 集群物理容量预警" || warning.fields["capacityScope"] != "minio_cluster" {
		t.Fatalf("capacity warning omitted cluster scope: %+v", warning)
	}
	denied.Store(true)
	usage, err = targets.GetUsage(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if usage.DiskUsage != nil || usage.CapacityError == "" || strings.Contains(usage.CapacityError, "monitoring-token") {
		t.Fatalf("invalid failure result: %+v", usage)
	}
	// 备份下发只能包含 S3 传输凭据，不能带上 Master 的监控权限。
	spec, err := svc.GetTaskSpec(ctx, owner, 1)
	if err != nil {
		t.Fatal(err)
	}
	assertTransferConfig := func(raw json.RawMessage) {
		t.Helper()
		var config map[string]any
		if err := json.Unmarshal(raw, &config); err != nil {
			t.Fatal(err)
		}
		if _, ok := config["minioMetricsToken"]; ok {
			t.Fatal("monitoring token forwarded to Agent")
		}
		if _, ok := config["minioCapacity"]; ok {
			t.Fatal("Agent should not query cluster capacity")
		}
		if config["accessKeyId"] != "backup-key" || config["secretAccessKey"] != "backup-secret" {
			t.Fatal("S3 transfer credentials were lost")
		}
	}
	assertTransferConfig(spec.StorageTargets[0].Config)
	// 恢复下发使用相同的过滤规则。
	h := newRestoreTestHarness(t, true)
	restoreTarget, err := h.service.targets.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	restoreTarget.Type = target.Type
	var config map[string]any
	if err := svc.cipher.DecryptJSON(target.ConfigCiphertext, &config); err != nil {
		t.Fatal(err)
	}
	restoreTarget.ConfigCiphertext, err = h.service.cipher.EncryptJSON(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.service.targets.Update(ctx, restoreTarget); err != nil {
		t.Fatal(err)
	}
	task, err := h.tasks.FindByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	restoreOwner, err := h.nodes.FindByID(ctx, task.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	record := &model.BackupRecord{TaskID: task.ID, StorageTargetID: 1, NodeID: restoreOwner.ID, Status: model.BackupRecordStatusSuccess, FileName: "backup.tar.gz", StoragePath: "backup.tar.gz", StartedAt: time.Now().UTC()}
	if err := h.records.Create(ctx, record); err != nil {
		t.Fatal(err)
	}
	restore := &model.RestoreRecord{BackupRecordID: record.ID, TaskID: task.ID, NodeID: restoreOwner.ID, Status: model.RestoreRecordStatusRunning, StartedAt: time.Now().UTC()}
	if err := h.restores.Create(ctx, restore); err != nil {
		t.Fatal(err)
	}
	restoreSpec, err := h.service.GetAgentRestoreSpec(ctx, restoreOwner, restore.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertTransferConfig(restoreSpec.Storage.Config)
}

type minioCapacityWarningCapture struct {
	title  string
	fields map[string]any
}

func (c *minioCapacityWarningCapture) DispatchEvent(_ context.Context, _, title, _ string, fields map[string]any) error {
	c.title, c.fields = title, fields
	return nil
}

func TestWebDAVPlainPasswordReachesOnlyTheTestServerAndIsPreserved(t *testing.T) {
	ctx := t.Context()
	const password = " test, with:spaces' and symbols = "
	var hits atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "alice" || pass != password {
			t.Error("incorrect WebDAV credentials")
			w.WriteHeader(401)
			return
		}
		switch r.Method {
		case "MKCOL":
			w.WriteHeader(201)
		case "PROPFIND":
			hits.Add(1)
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(207)
			if _, err := w.Write([]byte(`<?xml version="1.0"?><d:multistatus xmlns:d="DAV:"/>`)); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(405)
		}
	}))
	defer local.Close()
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	s := NewStorageTargetService(svc.storageRepo, nil, storageRclone.NewDefaultRegistry(), svc.cipher)
	p := StorageTargetUpsertInput{Name: "webdav", Type: "webdav", Enabled: true, PasswordFormat: "plain", Config: map[string]any{"endpoint": local.URL, "username": "alice", "Password": password}}
	target, err := s.Create(ctx, p)
	if err != nil {
		t.Fatalf("create WebDAV: %v", err)
	}
	if target.Config["password"] != "********" || target.Config["username"] != "********" || p.Config["Password"] != password {
		t.Fatal("unexpected password response or input mutation")
	}
	id := target.ID
	if err := s.TestConnection(ctx, StorageTargetTestInput{TargetID: &id}); err != nil {
		t.Fatalf("test WebDAV: %v", err)
	}
	p.Config = target.Config
	p.Config["basePath"] = "draft"
	if err := s.TestConnection(ctx, StorageTargetTestInput{TargetID: &id, Payload: p}); err != nil {
		t.Fatalf("draft test: %v", err)
	}
	if _, err := s.Update(ctx, id, p); err != nil {
		t.Fatalf("update WebDAV: %v", err)
	}
	if err := s.TestConnection(ctx, StorageTargetTestInput{TargetID: &id}); err != nil {
		t.Fatalf("saved test: %v", err)
	}
	if hits.Load() < 3 {
		t.Fatal("missing authenticated WebDAV list requests")
	}
}

type diagnosticFactory struct{ storageRclone.LocalDiskFactory }
type diagnosticProvider struct{ storage.StorageProvider }

func (diagnosticFactory) New(context.Context, map[string]any) (storage.StorageProvider, error) {
	return diagnosticProvider{}, nil
}
func (diagnosticProvider) TestConnection(context.Context) error {
	return fmt.Errorf("remote answered with private-marker: %w", context.DeadlineExceeded)
}

func TestStorageHealthAndManualTestsDoNotEchoRemoteErrors(t *testing.T) {
	ctx := t.Context()
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	s := NewStorageTargetService(svc.storageRepo, nil, storage.NewRegistry(diagnosticFactory{}), svc.cipher)
	id := uint(1)
	item, err := svc.storageRepo.FindByID(ctx, id)
	if err != nil || item == nil {
		t.Fatal(err)
	}
	item.LastTestStatus, item.LastTestMessage = "failed", "legacy private-marker"
	if err := svc.storageRepo.Update(ctx, item); err != nil {
		t.Fatal(err)
	}
	if detail, err := s.Get(ctx, id); err != nil || strings.Contains(detail.LastTestMessage, "private-marker") {
		t.Fatal("leaked legacy test output")
	}
	err = s.TestConnection(ctx, StorageTargetTestInput{TargetID: &id})
	if err == nil || !strings.Contains(err.Error(), "超时") || strings.Contains(err.Error(), "private-marker") {
		t.Fatal("unsafe manual response")
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			capture := &minioCapacityWarningCapture{}
			s.runHealthCheckOnce(ctx, capture, &sync.Mutex{}, make(map[uint]bool))
			message, ok := capture.fields["error"].(string)
			if !ok || message != err.Error() {
				t.Fatal("unexpected notification diagnostic")
			}
		}
		stored, readErr := svc.storageRepo.FindByID(ctx, id)
		if readErr != nil || stored == nil || stored.LastTestStatus != "failed" || stored.LastTestMessage != err.Error() {
			t.Fatal("persisted remote error")
		}
	}
}

type countedProbeFactory struct {
	storageRclone.LocalDiskFactory
	opened, checked, closed int
	fail                    bool
}
type countedProbe struct {
	storage.StorageProvider
	factory *countedProbeFactory
}

func (f *countedProbeFactory) New(context.Context, map[string]any) (storage.StorageProvider, error) {
	f.opened++
	if f.fail {
		return nil, fmt.Errorf("connection failed private-marker")
	}
	return &countedProbe{factory: f}, nil
}
func (p *countedProbe) TestConnection(ctx context.Context) error {
	if _, ok := ctx.Deadline(); !ok {
		return fmt.Errorf("probe missing deadline")
	}
	p.factory.checked++
	return nil
}
func (p *countedProbe) Shutdown(context.Context) error { p.factory.closed++; return nil }

func TestDraftTestOnlyOpensOneConnectionAndClosesIt(t *testing.T) {
	svc, _, _, _, _, _ := newAgentServicePoolTestHarness(t)
	factory := &countedProbeFactory{}
	s := NewStorageTargetService(svc.storageRepo, nil, storage.NewRegistry(factory), svc.cipher)
	ctx := t.Context()
	id := uint(1)
	p := StorageTargetUpsertInput{Name: "disk", Type: "local_disk", Config: map[string]any{"basePath": t.TempDir()}}
	if err := s.TestConnection(ctx, StorageTargetTestInput{TargetID: &id, Payload: p}); err != nil {
		t.Fatal(err)
	}
	if factory.opened != 1 || factory.checked != 1 || factory.closed != 1 {
		t.Fatal("draft test leaked or opened additional clients")
	}
	if _, err := s.Update(ctx, id, p); err != nil {
		t.Fatal(err)
	}
	if factory.opened != 2 || factory.checked != 1 || factory.closed != 2 {
		t.Fatal("save leaked a connection or forced a write test")
	}
	factory.fail = true
	if err := s.TestConnection(ctx, StorageTargetTestInput{TargetID: &id}); err == nil || strings.Contains(err.Error(), "private-marker") {
		t.Fatal("provider error was ignored or leaked")
	}
	got, err := s.Get(ctx, id)
	if err != nil || got.LastTestStatus != "failed" || got.LastTestedAt == nil || strings.Contains(got.LastTestMessage, "private-marker") {
		t.Fatal("client initialization failure not recorded safely")
	}
}

func TestStorageCapacityReleasesConnectionsAndSkipsDisabledTargets(t *testing.T) {
	svc, _, records, _, _, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	f := &countedProbeFactory{}
	s := NewStorageTargetService(svc.storageRepo, nil, storage.NewRegistry(f), svc.cipher)
	s.SetBackupRecordRepository(records)
	if _, err := s.GetUsage(ctx, 1); err != nil || f.opened != 1 || f.closed != 1 {
		t.Fatal("capacity client was not released")
	}
	setWriteTargetEnabled(t, svc.storageRepo, 1, false)
	usage, err := s.GetUsage(ctx, 1)
	if err != nil || usage.RecordCount != 1 || usage.DiskUsage != nil || f.opened != 1 {
		t.Fatal("disabled target contacted or lost historical usage")
	}
}

func TestStorageTargetUsageIncludesOtherSuccessfulDirectWrites(t *testing.T) {
	svc, db, records, _, _, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	s := NewStorageTargetService(svc.storageRepo, nil, storageRclone.NewDefaultRegistry(), svc.cipher)
	s.SetBackupRecordRepository(records)
	backup := &model.BackupRecord{TaskID: 1, StorageTargetID: 2, Status: "success", FileSize: 450, StorageUploadResults: `[{"storageTargetId":1,"status":"success"}]`}
	if err := records.Create(ctx, backup); err != nil {
		t.Fatal(err)
	}
	replicated := &model.BackupRecord{TaskID: 1, StorageTargetID: 2, Status: "success", FileSize: 25}
	if err := records.Create(ctx, replicated); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ReplicationRecord{BackupRecordID: replicated.ID, DestTargetID: 1, SourceTargetID: 2, Status: "success", FileSize: 25}).Error; err != nil {
		t.Fatal(err)
	}
	usage, err := s.GetUsage(ctx, 1)
	if err != nil || usage.RecordCount != 1 || usage.PrimaryBytes != 0 || usage.AdditionalCount != 1 || usage.ReplicaCount != 1 || usage.AdditionalBytes != 450 || usage.ReplicaBytes != 25 || usage.TotalSize != 475 {
		t.Fatalf("storage breakdown: %+v %v", usage, err)
	}
}

func TestStorageInventoryUsesOneSnapshotWithoutOpeningProviders(t *testing.T) {
	svc, _, records, _, _, _ := newAgentServicePoolTestHarness(t)
	ctx := t.Context()
	second := &model.StorageTarget{Name: "cold", Type: "local_disk", Enabled: true, ConfigCiphertext: "broken"}
	if err := svc.storageRepo.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	s := NewStorageTargetService(svc.storageRepo, nil, storage.NewRegistry(), svc.cipher)
	counted := &storageUsageCountingRecordRepo{BackupRecordRepository: records}
	s.SetBackupRecordRepository(counted)
	basic, err := s.List(ctx)
	if err != nil || len(basic) != 2 || basic[0].Recorded != nil || counted.usageCalls != 0 {
		t.Fatal("unexpected aggregate for target selector")
	}
	all, err := s.ListWithUsage(ctx)
	if err != nil || len(all) != 2 || counted.usageCalls != 1 {
		t.Fatalf("snapshot: %v, calls %d", err, counted.usageCalls)
	}
	for _, target := range all {
		if target.Recorded == nil || (target.Recorded.RecordCount == 1) != (target.ID == 1) {
			t.Fatalf("wrong breakdown: %+v", target.Recorded)
		}
	}
	capacity, err := s.GetCapacity(ctx, second.ID)
	if err != nil || capacity.CapacityError == "" || counted.usageCalls != 1 {
		t.Fatal("expected an isolated capacity error")
	}
}
