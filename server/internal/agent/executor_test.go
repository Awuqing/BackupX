package agent

import (
	"archive/tar"
	backupcrypto "backupx/server/pkg/crypto"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/storage"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestReportRecordFailureUsesFinalizationContextAndLogsUpdateError(t *testing.T) {
	requestCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		http.Error(w, "master unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	core, observed := observer.New(zapcore.ErrorLevel)
	executor := NewExecutor(NewMasterClient(server.URL, "token", false), t.TempDir())
	executor.SetLogger(zap.New(core))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	executor.reportRecordFailure(ctx, 42, "backup failed")

	if requestCount != 1 {
		t.Fatalf("terminal update requests = %d, want 1 despite canceled command context", requestCount)
	}
	if observed.Len() != 1 || observed.All()[0].Message != "report backup failure to master failed" {
		t.Fatalf("observed logs = %#v", observed.All())
	}
}

func TestBuildBackupTaskSpecParsesJSONSourcePaths(t *testing.T) {
	spec := &TaskSpec{
		TaskID:          7,
		Name:            "root-files",
		Type:            "file",
		SourcePaths:     `["/root","/etc"]`,
		ExcludePatterns: `["*.log","tmp"]`,
	}

	got := buildBackupTaskSpec(spec, time.Unix(0, 0), "/var/lib/backupx-agent/tmp")

	if !reflect.DeepEqual(got.SourcePaths, []string{"/root", "/etc"}) {
		t.Fatalf("source paths = %#v", got.SourcePaths)
	}
	if !reflect.DeepEqual(got.ExcludePatterns, []string{"*.log", "tmp"}) {
		t.Fatalf("exclude patterns = %#v", got.ExcludePatterns)
	}
}

func TestParseStringListFieldKeepsLegacyLineFormat(t *testing.T) {
	got := parseStringListField("/root\n /etc \n")
	want := []string{"/root", "/etc"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paths = %#v, want %#v", got, want)
	}
}

func TestExecuteRunTaskRecordsPerTargetUploadResults(t *testing.T) {
	exhausted := int64(0)
	sourceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	var finalUpdate RecordUpdate
	var updates []RecordUpdate
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/tasks/1":
			writeAgentEnvelope(t, w, TaskSpec{
				TaskID:      1,
				Name:        "site",
				Type:        "file",
				SourcePath:  sourceDir,
				Compression: "gzip",
				StorageTargets: []StorageTargetConfig{
					{ID: 11, Name: "broken", Type: "agent_test_storage", Config: json.RawMessage(`{"name":"broken"}`)},
					{ID: 12, Name: "ok", Type: "agent_test_storage", Config: json.RawMessage(`{"name":"ok"}`)},
					{ID: 13, Name: "full", Type: "agent_test_storage", RemainingBytes: &exhausted},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/records/99":
			var update RecordUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatalf("Decode update returned error: %v", err)
			}
			updates = append(updates, update)
			if update.Status != "" {
				finalUpdate = update
			}
			writeAgentEnvelope(t, w, map[string]string{"status": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewExecutor(NewMasterClient(server.URL, "token", false), filepath.Join(t.TempDir(), "tmp"))
	factory := &agentTestStorageFactory{
		providers: map[string]*agentTestStorageProvider{
			"broken": {name: "broken", failUpload: true},
			"ok":     {name: "ok", objects: map[string][]byte{}},
		},
	}
	executor.storageRegistry = storage.NewRegistry(factory)

	if err := executor.ExecuteRunTask(context.Background(), 1, 99); err != nil {
		t.Fatalf("ExecuteRunTask returned error: %v", err)
	}
	if len(updates) == 0 || finalUpdate.Status != "success" {
		t.Fatalf("expected final success update, got updates=%#v final=%#v", updates, finalUpdate)
	}
	if finalUpdate.StorageTargetID != 12 {
		t.Fatalf("expected first successful target 12, got %d", finalUpdate.StorageTargetID)
	}
	if len(finalUpdate.StorageUploadResults) != 3 {
		t.Fatalf("expected three upload results, got %#v", finalUpdate.StorageUploadResults)
	}
	if result := finalUpdate.StorageUploadResults[2]; result.Status != "failed" || !strings.Contains(result.Error, "配额") {
		t.Fatalf("quota result: %+v", result)
	}
	if finalUpdate.StorageUploadResults[0].Status != "failed" || finalUpdate.StorageUploadResults[1].Status != "success" {
		t.Fatalf("unexpected upload results: %#v", finalUpdate.StorageUploadResults)
	}
	if finalUpdate.StoragePath == "" || finalUpdate.FileSize <= 0 || finalUpdate.Checksum == "" {
		t.Fatalf("expected artifact metadata in final update, got %#v", finalUpdate)
	}
	for name, provider := range factory.providers {
		if provider.closed != 1 {
			t.Fatalf("provider %s closed %d times", name, provider.closed)
		}
	}
	if err := executor.DeleteStorageObject(t.Context(), factory.Type(), map[string]any{"name": "ok"}, finalUpdate.StoragePath); err != nil {
		t.Fatal(err)
	}
	if provider := factory.providers["ok"]; provider.closed != 2 || len(provider.objects) != 0 {
		t.Fatal("agent deletion did not release its own client")
	}
}

func TestExecuteRunTaskRelaysMasterLocalDiskTarget(t *testing.T) {
	queuedAt := time.Date(2022, 1, 1, 23, 59, 59, 0, time.UTC)
	sourceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte("centralize me"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	var relayed []byte
	var finalUpdate RecordUpdate
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/tasks/1":
			writeAgentEnvelope(t, w, TaskSpec{
				TaskID:          1,
				Name:            "remote-source",
				RecordStartedAt: &queuedAt,
				Type:            "file",
				SourcePath:      sourceDir,
				Compression:     "gzip",
				StorageTargets: []StorageTargetConfig{{
					ID: 11, Name: "master-disk", Type: storage.TypeLocalDisk, TransferMode: storage.TransferModeMasterRelay,
				}},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/agent/records/99/artifacts/11":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatalf("ReadAll relayed body: %v", err)
			}
			digest := sha256.Sum256(body)
			if got := r.Header.Get("X-BackupX-SHA256"); got != fmt.Sprintf("%x", digest[:]) {
				t.Fatalf("relay checksum header = %q", got)
			}
			objectKey := r.Header.Get("X-BackupX-Object-Key")
			if !strings.Contains(objectKey, "/220101/records/99/") || r.ContentLength != int64(len(body)) {
				t.Fatalf("invalid relay metadata: key=%q length=%d body=%d", objectKey, r.ContentLength, len(body))
			}
			relayed = append([]byte(nil), body...)
			writeAgentEnvelope(t, w, map[string]string{"status": "ok"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/records/99":
			var update RecordUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatalf("Decode update returned error: %v", err)
			}
			if update.Status != "" {
				finalUpdate = update
			}
			writeAgentEnvelope(t, w, map[string]string{"status": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewExecutor(NewMasterClient(server.URL, "token", false), filepath.Join(t.TempDir(), "tmp"))
	if err := executor.ExecuteRunTask(context.Background(), 1, 99); err != nil {
		t.Fatalf("ExecuteRunTask returned error: %v", err)
	}
	if len(relayed) == 0 {
		t.Fatal("expected artifact bytes to be streamed through Master")
	}
	if finalUpdate.Status != "success" || finalUpdate.StorageTransferMode != storage.TransferModeMasterRelay {
		t.Fatalf("unexpected final relay update: %#v", finalUpdate)
	}
	if len(finalUpdate.StorageUploadResults) != 1 || finalUpdate.StorageUploadResults[0].TransferMode != storage.TransferModeMasterRelay {
		t.Fatalf("unexpected relay target result: %#v", finalUpdate.StorageUploadResults)
	}
}

func TestExecuteRestoreDownloadsMasterRelayedArtifact(t *testing.T) {
	var archive bytes.Buffer
	tarWriter := tar.NewWriter(&archive)
	content := []byte("restored through Master")
	header := &tar.Header{Name: "site/index.html", Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}
	if err := tarWriter.WriteHeader(header); err != nil {
		t.Fatalf("WriteHeader returned error: %v", err)
	}
	if _, err := tarWriter.Write(content); err != nil {
		t.Fatalf("Write returned error: %v", err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	artifact := append([]byte(nil), archive.Bytes()...)
	digest := sha256.Sum256(artifact)
	restoreRoot := t.TempDir()
	restoreSource := filepath.Join(restoreRoot, "site")
	artifactRequests := 0
	var finalUpdate RestoreUpdate

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/restores/77/spec":
			writeAgentEnvelope(t, w, RestoreSpec{
				RestoreRecordID: 77,
				BackupRecordID:  99,
				TaskID:          1,
				TaskName:        "remote-source",
				Type:            "file",
				SourcePath:      restoreSource,
				Storage: StorageTargetConfig{
					ID: 11, Name: "master-disk", Type: storage.TypeLocalDisk, TransferMode: storage.TransferModeMasterRelay,
				},
				StoragePath: "BackupX/file/site.tar",
				FileName:    "site.tar",
				Checksum:    fmt.Sprintf("%x", digest[:]),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/restores/77/artifact":
			artifactRequests++
			if r.Header.Get("X-Agent-Token") != "token" {
				t.Fatalf("missing Agent token on relay download")
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(artifact)))
			_, _ = w.Write(artifact)
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/restores/77":
			var update RestoreUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatalf("Decode update returned error: %v", err)
			}
			if update.Status != "" {
				finalUpdate = update
			}
			writeAgentEnvelope(t, w, map[string]string{"status": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewExecutor(NewMasterClient(server.URL, "token", false), filepath.Join(t.TempDir(), "tmp"))
	if err := executor.ExecuteRestore(context.Background(), 77); err != nil {
		t.Fatalf("ExecuteRestore returned error: %v", err)
	}
	if artifactRequests != 1 {
		t.Fatalf("expected one relay artifact request, got %d", artifactRequests)
	}
	restored, err := os.ReadFile(filepath.Join(restoreRoot, "site", "index.html"))
	if err != nil {
		t.Fatalf("ReadFile returned error: %v", err)
	}
	if string(restored) != string(content) {
		t.Fatalf("restored content = %q, want %q", restored, content)
	}
	if finalUpdate.Status != "success" {
		t.Fatalf("unexpected final restore update: %#v", finalUpdate)
	}
}

func TestExecuteRunTaskReportsPerTargetUploadResultsWhenAllTargetsFail(t *testing.T) {
	sourceDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte("hello"), 0o644); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	var finalUpdate RecordUpdate
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/tasks/1":
			writeAgentEnvelope(t, w, TaskSpec{
				TaskID:      1,
				Name:        "site",
				Type:        "file",
				SourcePath:  sourceDir,
				Compression: "gzip",
				StorageTargets: []StorageTargetConfig{
					{ID: 11, Name: "broken-a", Type: "agent_test_storage", Config: json.RawMessage(`{"name":"broken-a"}`)},
					{ID: 12, Name: "broken-b", Type: "agent_test_storage", Config: json.RawMessage(`{"name":"broken-b"}`)},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/records/99":
			var update RecordUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatalf("Decode update returned error: %v", err)
			}
			if update.Status != "" {
				finalUpdate = update
			}
			writeAgentEnvelope(t, w, map[string]string{"status": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	executor := NewExecutor(NewMasterClient(server.URL, "token", false), filepath.Join(t.TempDir(), "tmp"))
	executor.storageRegistry = storage.NewRegistry(&agentTestStorageFactory{
		providers: map[string]*agentTestStorageProvider{
			"broken-a": {name: "broken-a", failUpload: true},
			"broken-b": {name: "broken-b", failUpload: true},
		},
	})

	if err := executor.ExecuteRunTask(context.Background(), 1, 99); err == nil {
		t.Fatal("expected ExecuteRunTask to return upload failure")
	}
	if finalUpdate.Status != "failed" {
		t.Fatalf("expected final failed update, got %#v", finalUpdate)
	}
	if len(finalUpdate.StorageUploadResults) != 2 {
		t.Fatalf("expected failed update to keep per-target results, got %#v", finalUpdate.StorageUploadResults)
	}
	for _, item := range finalUpdate.StorageUploadResults {
		if item.Status != "failed" || item.Error == "" {
			t.Fatalf("unexpected upload result: %#v", item)
		}
	}
}

type agentTestStorageFactory struct {
	providers map[string]*agentTestStorageProvider
}

func (f *agentTestStorageFactory) Type() storage.ProviderType {
	return "agent_test_storage"
}

func (f *agentTestStorageFactory) SensitiveFields() []string { return nil }

func (f *agentTestStorageFactory) New(_ context.Context, config map[string]any) (storage.StorageProvider, error) {
	name, _ := config["name"].(string)
	provider := f.providers[name]
	if provider == nil {
		return nil, fmt.Errorf("unknown provider %q", name)
	}
	return provider, nil
}

type agentTestStorageProvider struct {
	name       string
	failUpload bool
	objects    map[string][]byte
	closed     int
}

func (p *agentTestStorageProvider) Shutdown(context.Context) error {
	p.closed++
	return nil
}

func (p *agentTestStorageProvider) Type() storage.ProviderType { return "agent_test_storage" }
func (p *agentTestStorageProvider) TestConnection(context.Context) error {
	return nil
}
func (p *agentTestStorageProvider) Upload(_ context.Context, objectKey string, reader io.Reader, _ int64, _ map[string]string) error {
	if p.failUpload {
		return fmt.Errorf("upload failed for %s", p.name)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	if p.objects == nil {
		p.objects = map[string][]byte{}
	}
	p.objects[objectKey] = data
	return nil
}
func (p *agentTestStorageProvider) Download(_ context.Context, objectKey string) (io.ReadCloser, error) {
	data, ok := p.objects[objectKey]
	if !ok {
		return nil, fmt.Errorf("object %s not found", objectKey)
	}
	return io.NopCloser(strings.NewReader(string(data))), nil
}
func (p *agentTestStorageProvider) Delete(_ context.Context, objectKey string) error {
	delete(p.objects, objectKey)
	return nil
}
func (p *agentTestStorageProvider) List(context.Context, string) ([]storage.ObjectInfo, error) {
	return nil, nil
}

func writeAgentEnvelope(t *testing.T, w http.ResponseWriter, data any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{"code": "OK", "data": data}); err != nil {
		t.Fatalf("Encode response returned error: %v", err)
	}
}

func TestAgentDatabaseNamesPreserveRawScopeForRunnerValidation(t *testing.T) {
	for _, kind := range []string{"mongodb", "saphana", "sqlserver", "mysql", "postgresql"} {
		for _, raw := range []string{"", "one,", "one;two", ",,", "db", "a,b,c", "a\nb\nc", "a; b ,\nc\n"} {
			task := buildBackupTaskSpec(&TaskSpec{Type: kind, DBName: raw}, time.Now(), t.TempDir())
			restore := buildRestoreBackupTaskSpec(&RestoreSpec{Type: kind, DBName: raw}, time.Now(), t.TempDir())
			if !reflect.DeepEqual(task.Database.Names, []string{raw}) || !reflect.DeepEqual(restore.Database.Names, []string{raw}) {
				t.Fatalf("lost %s name %q", kind, raw)
			}
		}
	}

}

func TestSQLServerSpecsPreserveInstanceAndTLS(t *testing.T) {
	extra := `{"instanceName":"SQLEXPRESS","trustServerCertificate":true}`
	backupSpec := buildBackupTaskSpec(&TaskSpec{Type: "sqlserver", DBName: "app", ExtraConfig: extra}, time.Now(), t.TempDir())
	restoreSpec := buildRestoreBackupTaskSpec(&RestoreSpec{Type: "sqlserver", DBName: "app", ExtraConfig: extra}, time.Now(), t.TempDir())
	if backupSpec.Database.ExtraConfig != extra || restoreSpec.Database.ExtraConfig != extra {
		t.Fatal("SQL Server instance/TLS options were lost on the agent")
	}
	if _, err := NewExecutor(nil, t.TempDir()).backupRegistry.Runner("sqlserver"); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedAgentBackupAndRestoreRoundTrip(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(source, "hello.txt")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	master := bytes.Repeat([]byte{7}, 32)
	key := backupcrypto.RecordKey(master, 99)
	provider := &agentTestStorageProvider{name: "ok", objects: map[string][]byte{}}
	var final RecordUpdate
	restored := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agent/tasks/1":
			if r.URL.Query().Get("recordId") != "99" {
				t.Error("missing record scope")
			}
			writeAgentEnvelope(t, w, TaskSpec{TaskID: 1, Name: "encrypted", Type: "file", SourcePath: source, Compression: "gzip", Encrypt: true, EncryptionKey: hex.EncodeToString(key), StorageTargets: []StorageTargetConfig{{ID: 1, Type: "agent_test_storage", Config: json.RawMessage(`{"name":"ok"}`)}}})
		case "/api/agent/records/99":
			var update RecordUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatal(err)
			}
			if update.Status != "" {
				final = update
			}
			writeAgentEnvelope(t, w, map[string]string{"status": "ok"})
		case "/api/agent/restores/5/spec":
			writeAgentEnvelope(t, w, RestoreSpec{RestoreRecordID: 5, BackupRecordID: 99, TaskID: 1, TaskName: "encrypted", Type: "file", SourcePath: source, Encrypt: true, EncryptionKey: hex.EncodeToString(key), Storage: StorageTargetConfig{ID: 1, Type: "agent_test_storage", Config: json.RawMessage(`{"name":"ok"}`)}, StoragePath: final.StoragePath, FileName: final.FileName, Checksum: final.Checksum})
		case "/api/agent/restores/5":
			var update RestoreUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatal(err)
			}
			if update.Status == "success" {
				restored = true
			}
			writeAgentEnvelope(t, w, map[string]string{"status": "ok"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	executor := NewExecutor(NewMasterClient(server.URL, "token", false), t.TempDir())
	executor.storageRegistry = storage.NewRegistry(&agentTestStorageFactory{providers: map[string]*agentTestStorageProvider{"ok": provider}})
	if err := executor.ExecuteRunTask(context.Background(), 1, 99); err != nil {
		t.Fatal(err)
	}
	if final.Status != "success" || !strings.HasSuffix(final.FileName, ".gz.enc") {
		t.Fatalf("bad encrypted report: %+v", final)
	}
	data := provider.objects[final.StoragePath]
	if !bytes.HasPrefix(data, []byte("BXENC2")) || bytes.Contains(data, []byte("original")) {
		t.Fatal("uploaded plaintext")
	}
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := executor.ExecuteRestore(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(file)
	if err != nil || string(actual) != "original" || !restored {
		t.Fatalf("roundtrip: %q %v success=%v", actual, err, restored)
	}
}

func TestDisabledTargetCannotOpenArtifactOrRelay(t *testing.T) {
	exec := &Executor{}
	target := StorageTargetConfig{ID: 7, Disabled: true, TransferMode: storage.TransferModeMasterRelay}
	err := exec.uploadToTarget(context.Background(), 1, target, "", "", 0, "", 1)
	if err == nil || !strings.Contains(err.Error(), "已停用") {
		t.Fatalf("unexpected upload error: %v", err)
	}
}

func TestAgentStorageQuotaRejectsBeforeOpeningAndAcceptsExactFit(t *testing.T) {
	remaining := int64(5)
	provider := &agentTestStorageProvider{}
	e := &Executor{storageRegistry: storage.NewRegistry(&agentTestStorageFactory{
		providers: map[string]*agentTestStorageProvider{"direct": provider},
	})}
	target := StorageTargetConfig{ID: 2, Type: "agent_test_storage", Config: json.RawMessage(`{"name":"direct"}`), RemainingBytes: &remaining}
	ctx := t.Context()
	if err := e.uploadToTarget(ctx, 1, target, "", "archive", 6, "", 1); err == nil || !strings.Contains(err.Error(), "配额") {
		t.Fatalf("unexpected quota error: %v", err)
	}
	file := filepath.Join(t.TempDir(), "artifact")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.uploadToTarget(ctx, 1, target, file, "archive", 5, "", 1); err != nil || string(provider.objects["archive"]) != "hello" {
		t.Fatalf("exact fit: %v", err)
	}
}
