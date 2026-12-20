package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"backupx/server/internal/config"
	"backupx/server/internal/repository"
	"backupx/server/internal/service"
)

// 只使用临时库、本地存储和进程内 HTTP 路由，不监听端口或读取用户配置。
type workflowClient struct {
	t        *testing.T
	router   http.Handler
	token    string
	close    func()
	commands repository.AgentCommandRepository
}

func newWorkflowClient(t *testing.T, dir, authRoute string) *workflowClient {
	t.Helper()
	cfg := config.Config{
		Server:   config.ServerConfig{Host: "127.0.0.1", Mode: "test", WebRoot: filepath.Join(dir, "web")},
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "master.db")},
		Backup:   config.BackupConfig{TempDir: filepath.Join(dir, "scratch"), MaxConcurrent: 2},
		Security: config.SecurityConfig{JWTExpire: "1h"},
		Log:      config.LogConfig{Level: "error"},
	}
	if err := os.MkdirAll(cfg.Backup.TempDir, 0700); err != nil {
		t.Fatal(err)
	}
	application, err := New(t.Context(), cfg, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	client := &workflowClient{t: t, router: application.httpServer.Handler, close: application.Close}
	client.commands = repository.NewAgentCommandRepository(application.db)
	var session struct{ Token string }
	credentials := map[string]string{"username": "admin", "password": "local-workflow-fixture"}
	if authRoute == "/auth/setup" {
		credentials["displayName"] = "Admin"
	}
	client.call(authRoute, credentials, &session)
	if session.Token == "" {
		t.Fatal("no admin session")
	}
	client.token = session.Token
	return client
}

func (c *workflowClient) call(route string, input, result any) http.Header {
	c.t.Helper()
	method := http.MethodGet
	var data []byte
	if input != nil {
		method = http.MethodPost
		body, err := json.Marshal(input)
		if err != nil {
			c.t.Fatal(err)
		}
		data = body
	}
	req := httptest.NewRequestWithContext(c.t.Context(), method, "/api"+route, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	rec := httptest.NewRecorder()
	c.router.ServeHTTP(rec, req)
	var reply struct {
		Code string
		Data json.RawMessage
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil {
		c.t.Fatalf("%s: HTTP %d: %v", route, rec.Code, err)
	}
	if rec.Code != http.StatusOK || reply.Code != "OK" {
		c.t.Fatalf("%s: HTTP %d %s", route, rec.Code, reply.Code)
	}
	if err := json.Unmarshal(reply.Data, result); err != nil {
		c.t.Fatalf("%s: %v", route, err)
	}
	return rec.Header()
}

func (c *workflowClient) create(route string, input any) uint {
	c.t.Helper()
	var created struct{ ID uint }
	c.call(route, input, &created)
	if created.ID == 0 {
		c.t.Fatalf("%s: missing id", route)
	}
	return created.ID
}

type workflowRecord struct {
	ID           uint
	Status       string
	FileName     string
	FileSize     int64
	Checksum     string
	BackupKind   string
	BaseRecordID uint
	TargetPath   string
}

func (c *workflowClient) run(kind, route string, input any) workflowRecord {
	c.t.Helper()
	id := c.create(route, input)
	path := fmt.Sprintf("/%s/records/%d", kind, id)
	deadline := time.Now().Add(15 * time.Second)
	for {
		var row workflowRecord
		c.call(path, nil, &row)
		if row.ID != id {
			c.t.Fatalf("%s returned a different record", path)
		}
		if row.Status == "success" {
			return row
		}
		if row.Status != "running" || time.Now().After(deadline) {
			c.t.Fatalf("%s ended with status %q", path, row.Status)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestEncryptedDifferentialRestoreWorkflow(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	store := filepath.Join(dir, "local")
	restore := filepath.Join(dir, "restored")
	for _, folder := range []string{source, store, restore} {
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("unchanged.txt", "only in the full archive")
	write("edit.txt", "version 1")
	write("skip.txt", "not selected")
	client := newWorkflowClient(t, dir, "/auth/setup")
	target := client.create("/storage-targets", map[string]any{"name": "disk", "type": "local_disk", "enabled": true, "config": map[string]string{"basePath": store}})
	task := client.create("/backup/tasks", map[string]any{
		"name": "files", "type": "file", "enabled": true, "sourcePaths": []string{source},
		"storageTargetId": target, "compression": "gzip", "encrypt": true,
		"backupMode": "differential", "diffFullIntervalDays": 7,
	})
	run := fmt.Sprintf("/backup/tasks/%d/run", task)
	full := client.run("backup", run, struct{}{})
	if full.BackupKind != "full" {
		t.Fatalf("initial kind %q", full.BackupKind)
	}
	write("edit.txt", "version 2 with a different size")
	write("新增.txt", "new file")
	diff := client.run("backup", run, struct{}{})
	if diff.BackupKind != "differential" || diff.BaseRecordID != full.ID {
		t.Fatalf("unexpected chain: %+v", diff)
	}
	// 关闭数据库和后台任务，再复用原数据目录，验证自动生成的加密密钥及差异链仍可用。
	client.close()
	client = newWorkflowClient(t, dir, "/auth/login")
	item := fmt.Sprintf("/backup/records/%d", diff.ID)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api"+item+"/download", nil)
	req.Header.Set("Authorization", "Bearer "+client.token)
	file := httptest.NewRecorder()
	client.router.ServeHTTP(file, req)
	kind, params, err := mime.ParseMediaType(file.Header().Get("Content-Disposition"))
	if err != nil || kind != "attachment" || params["filename"] != diff.FileName || file.Code != http.StatusOK {
		t.Fatalf("unexpected download: %d %v (%v)", file.Code, file.Header(), err)
	}
	if file.Header().Get("Content-Length") != fmt.Sprint(diff.FileSize) || int64(file.Body.Len()) != diff.FileSize ||
		fmt.Sprintf("%x", sha256.Sum256(file.Body.Bytes())) != diff.Checksum {
		t.Fatal("download does not match the recorded encrypted archive")
	}
	client.run("verify", item+"/verify", map[string]string{"mode": "deep"})
	write("edit.txt", "after backup")
	result := client.run("restore", item+"/restore", map[string]any{
		"selectedPaths": []string{"source/unchanged.txt", "source/edit.txt", "source/新增.txt"},
		"targetPath":    restore,
	})
	if result.TargetPath != restore {
		t.Fatal("wrong restore destination")
	}
	for name, want := range map[string]string{
		"unchanged.txt": "only in the full archive", "edit.txt": "version 2 with a different size", "新增.txt": "new file",
	} {
		got, err := os.ReadFile(filepath.Join(restore, "source", name))
		if err != nil || string(got) != want {
			t.Fatalf("restored %s: %q %v", name, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(restore, "source", "skip.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unselected path: %v", err)
	}
	if original, err := os.ReadFile(filepath.Join(source, "edit.txt")); err != nil || string(original) != "after backup" {
		t.Fatal("restore changed live source")
	}
}

func TestReplicatedRestoreRequiresEveryArchiveOnOneTarget(t *testing.T) {
	dir := t.TempDir()
	client := newWorkflowClient(t, dir, "/auth/setup")
	local := func(name string) uint {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		return client.create("/storage-targets", map[string]any{"name": name, "type": "local_disk", "enabled": true, "config": map[string]string{"basePath": path}})
	}
	primary, replica := local("primary"), local("replica")
	source := filepath.Join(dir, "files")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "base"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	task := client.create("/backup/tasks", map[string]any{
		"name": "replicated", "type": "file", "sourcePaths": []string{source}, "enabled": true,
		"storageTargetId": primary, "compression": "gzip", "encrypt": true,
		"backupMode": "differential", "diffFullIntervalDays": 7,
	})
	run := fmt.Sprintf("/backup/tasks/%d/run", task)
	full := client.run("backup", run, struct{}{})
	if err := os.WriteFile(filepath.Join(source, "added"), []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	diff := client.run("backup", run, struct{}{})
	if diff.BaseRecordID != full.ID {
		t.Fatal("missing differential base")
	}
	item := fmt.Sprintf("/backup/records/%d", diff.ID)
	check := func(matched int, ready bool) {
		t.Helper()
		var options []service.RestoreSource
		client.call(item+"/restore-sources", nil, &options)
		if len(options) != 1 || options[0].TargetID != replica || options[0].Required != 2 || options[0].Matched != matched || options[0].Selectable != ready {
			t.Fatalf("source list: %+v", options)
		}
	}
	destination := map[string]uint{"destTargetId": replica}
	client.run("replication", item+"/replicate", destination)
	check(1, false)
	client.run("replication", fmt.Sprintf("/backup/records/%d/replicate", full.ID), destination)
	check(2, true)
	if err := os.Rename(filepath.Join(dir, "primary"), filepath.Join(dir, "offline")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "restore")
	restore := client.run("restore", item+"/restore", map[string]any{"targetPath": out, "sourceTargetId": replica})
	var detail service.RestoreRecordDetail
	client.call(fmt.Sprintf("/restore/records/%d", restore.ID), nil, &detail)
	if detail.SourceTargetID != replica || detail.SourceTargetName != "replica" {
		t.Fatal("missing replica in history")
	}
	for path, want := range map[string]string{"base": "first", "added": "second"} {
		got, err := os.ReadFile(filepath.Join(out, "files", path))
		if err != nil || string(got) != want {
			t.Fatalf("replica restore %s: %q %v", path, got, err)
		}
	}
}

func TestPartialWriteWorkflowKeepsTheUsableCopy(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "invoice.txt"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	client := newWorkflowClient(t, dir, "/auth/setup")
	disk := func(name string, quota int) uint {
		return client.create("/storage-targets", map[string]any{"name": name, "type": "local_disk", "enabled": true, "quotaBytes": quota, "config": map[string]string{"basePath": filepath.Join(dir, name)}})
	}
	full, available := disk("limited", 1), disk("available", 0)
	task := client.create("/backup/tasks", map[string]any{
		"name": "files", "type": "file", "enabled": true, "sourcePaths": []string{source},
		"storageTargetId": full, "storageTargetIds": []uint{full, available}, "compression": "gzip", "maxBackups": 1,
	})
	for range 2 {
		client.run("backup", fmt.Sprintf("/backup/tasks/%d/run", task), struct{}{})
	}
	var page service.BackupRecordPage
	client.call("/backup/records/page?partial=true&pageSize=1&page=2", nil, &page)
	if page.Total != 2 || page.Counts["success"] != 2 || len(page.Items) != 1 || page.Page != 2 {
		t.Fatalf("partial history not retained: %+v", page)
	}
	row := page.Items[0]
	if row.UploadedTargets != 1 || row.FailedTargets != 1 || row.StorageTargetID != available {
		t.Fatalf("unexpected write counts or selected copy: %+v", row)
	}
	path := fmt.Sprintf("/backup/records/%d", row.ID)
	var detail service.BackupRecordDetail
	client.call(path, nil, &detail)
	if len(detail.StorageUploadResults) != 2 || detail.StorageUploadResults[0].StorageTargetID != full || detail.StorageUploadResults[0].Status != "failed" || detail.StorageUploadResults[0].Error == "" {
		t.Fatal("failed target missing from detail")
	}
	client.run("verify", path+"/verify", map[string]string{"mode": "deep"})
}
