package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/storage"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestAgentCommandsRelayZstdArchiveAndRestore(t *testing.T) {
	src := filepath.Join(t.TempDir(), "site")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	content := []byte("sample site\n")
	file := filepath.Join(src, "index.html")
	if err := os.WriteFile(file, content, 0600); err != nil {
		t.Fatal(err)
	}
	target := StorageTargetConfig{ID: 8, Name: "relay", Type: storage.TypeLocalDisk, TransferMode: storage.TransferModeMasterRelay}
	var artifact []byte
	var key, checksum string
	var final RecordUpdate
	run := pollCommandFixture(t, "run_task", map[string]uint{"taskId": 3, "recordId": 4}, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/agent/tasks/3":
			if r.URL.Query().Get("recordId") != "4" {
				t.Fatal("missing backup record")
			}
			return flowReply(200, TaskSpec{TaskID: 3, Name: "site", Type: "file", SourcePath: src, Compression: "zstd", StorageTargets: []StorageTargetConfig{target}})
		case "/api/agent/records/4/artifacts/8":
			var err error
			artifact, err = io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			key = r.Header.Get("X-BackupX-Object-Key")
			checksum = fmt.Sprintf("%x", sha256.Sum256(artifact))
			if r.Method != "PUT" || r.ContentLength != int64(len(artifact)) || !strings.HasSuffix(key, ".zst") || r.Header.Get("X-BackupX-SHA256") != checksum {
				t.Fatal("artifact metadata mismatch")
			}
		case "/api/agent/records/4":
			var update RecordUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatal(err)
			}
			if update.Status != "" {
				final = update
			}
		default:
			t.Fatalf("unexpected backup path %s", r.URL.Path)
		}
		return flowReply(200, nil)
	})
	var ids struct{ TaskID, RecordID uint }
	if err := json.Unmarshal(run.Result, &ids); err != nil || ids.TaskID != 3 || ids.RecordID != 4 || !run.Success || len(artifact) == 0 || final.Status != "success" || final.Checksum != checksum || final.StoragePath != key {
		t.Fatalf("backup result: %+v %+v (%v)", run, final, err)
	}
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	var restored RestoreUpdate
	restore := pollCommandFixture(t, "restore_record", map[string]uint{"restoreRecordId": 5}, func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/agent/restores/5/spec":
			return flowReply(200, RestoreSpec{RestoreRecordID: 5, TaskID: 3, Type: "file", SourcePath: src, Compression: "zstd", Artifacts: []RestoreArtifact{{BackupRecordID: 4, Storage: target, StoragePath: key, Checksum: checksum}}})
		case "/api/agent/restores/5/artifact":
			if r.Method != "GET" || r.URL.Query().Get("recordId") != "4" {
				t.Fatal("wrong restore artifact request")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(artifact))}, nil
		case "/api/agent/restores/5":
			var update RestoreUpdate
			if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
				t.Fatal(err)
			}
			if update.Status != "" {
				restored = update
			}
		default:
			t.Fatalf("unexpected restore path %s", r.URL.Path)
		}
		return flowReply(200, nil)
	})
	if !restore.Success || string(restore.Result) != `{"restoreRecordId":5}` || restored.Status != "success" {
		t.Fatalf("restore result: %+v %+v", restore, restored)
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(content, got) {
		t.Fatalf("restored content: %q %v", got, err)
	}
}

func TestAgentRestoreReportsFailedArtifactOnce(t *testing.T) {
	for _, kind := range []string{"unsupported", "corrupt", "malformed config", "unknown provider", "relay offline", "missing", "decompression", "decryption", "runner", "temp"} {
		t.Run(kind, func(t *testing.T) {
			source := filepath.Join(t.TempDir(), "site")
			spec := RestoreSpec{RestoreRecordID: 2, BackupRecordID: 1, TaskID: 3, Type: "file", SourcePath: source, StoragePath: "site.tar", FileName: "site.tar", Storage: StorageTargetConfig{ID: 1, TransferMode: storage.TransferModeMasterRelay}}
			want := ""
			switch kind {
			case "unsupported":
				spec.Type = "unknown"
				want = "不支持的备份类型"
			case "corrupt":
				spec.Checksum = strings.Repeat("0", 64)
				want = "SHA-256"
			case "malformed config":
				spec.Storage = StorageTargetConfig{Type: storage.TypeLocalDisk, Config: json.RawMessage(`[]`)}
				want = "解析存储配置"
			case "unknown provider":
				spec.Storage = StorageTargetConfig{Type: "invalid-provider"}
				want = "创建存储客户端"
			case "relay offline", "missing":
				want = "下载备份失败"
			case "decompression":
				spec.FileName += ".gz"
				want = "解压失败"
			case "decryption":
				spec.FileName += ".enc"
				spec.EncryptionKey = "invalid"
				want = "解密失败"
			case "runner":
				now := time.Now()
				spec.RestoreTime = &now
			case "temp":
				want = "create agent temp dir"
			}
			var terminal []RestoreUpdate
			a := flowAgent(t, func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/agent/restores/2/spec":
					return flowReply(200, spec)
				case "/api/agent/restores/2/artifact":
					if kind == "relay offline" {
						return nil, errors.New("offline")
					}
					if kind == "missing" {
						return flowReply(404, nil)
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("bad archive"))}, nil
				case "/api/agent/restores/2":
					var update RestoreUpdate
					if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
						t.Fatal(err)
					}
					if update.Status != "" {
						terminal = append(terminal, update)
					}
					return flowReply(200, nil)
				default:
					t.Fatalf("unexpected path %s", r.URL.Path)
				}
				return nil, nil
			})
			if kind == "temp" {
				a.executor.tempDir = filepath.Join(a.executor.tempDir, "not-a-directory")
				if err := os.WriteFile(a.executor.tempDir, []byte("keep"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := a.executor.ExecuteRestore(t.Context(), 2)
			if err == nil || len(terminal) != 1 || terminal[0].Status != "failed" || terminal[0].ErrorMessage == "" || !strings.Contains(terminal[0].ErrorMessage, want) {
				t.Fatalf("expected %q error: err=%v updates=%+v", want, err, terminal)
			}
			if kind != "temp" {
				if items, err := os.ReadDir(a.executor.tempDir); err != nil || len(items) != 0 {
					t.Fatalf("left temporary files: %v %v", items, err)
				}
			}
		})
	}
}

func TestAgentRunTaskReportsPreUploadFailures(t *testing.T) {
	for _, kind := range []string{"unsupported", "missing source", "no targets", "malformed config", "unknown provider", "relay rejection", "temp"} {
		t.Run(kind, func(t *testing.T) {
			source := t.TempDir()
			if err := os.WriteFile(filepath.Join(source, "item"), []byte("item"), 0600); err != nil {
				t.Fatal(err)
			}
			spec := TaskSpec{TaskID: 3, Name: "docs", Type: "file", SourcePath: source, Compression: "none"}
			why := ""
			switch kind {
			case "unsupported":
				spec.Type = "unknown"
				why = "不支持的备份类型"
			case "missing source":
				spec.SourcePath = filepath.Join(source, "missing")
			case "no targets":
				why = "没有关联的存储目标"
			case "malformed config":
				spec.StorageTargets = []StorageTargetConfig{{ID: 1, Type: storage.TypeLocalDisk, Config: json.RawMessage(`[]`)}}
				why = "parse storage config"
			case "unknown provider":
				spec.StorageTargets = []StorageTargetConfig{{ID: 1, Type: "unknown"}}
				why = "create provider"
			case "relay rejection":
				spec.StorageTargets = []StorageTargetConfig{{ID: 1, TransferMode: storage.TransferModeMasterRelay}}
				why = "http 503"
			case "temp":
				why = "create agent temp dir"
			}
			var terminal []RecordUpdate
			a := flowAgent(t, func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/agent/tasks/3":
					return flowReply(200, spec)
				case "/api/agent/records/4/artifacts/1":
					return flowReply(503, nil)
				case "/api/agent/records/4":
					var update RecordUpdate
					if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
						t.Fatal(err)
					}
					if update.Status != "" {
						terminal = append(terminal, update)
					}
					return flowReply(200, nil)
				default:
					t.Fatalf("unexpected path %s", r.URL.Path)
				}
				return nil, nil
			})
			if kind == "temp" {
				a.executor.tempDir = filepath.Join(a.executor.tempDir, "file")
				if err := os.WriteFile(a.executor.tempDir, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := a.executor.ExecuteRunTask(t.Context(), 3, 4)
			if err == nil || len(terminal) != 1 || terminal[0].Status != "failed" || terminal[0].ErrorMessage == "" || !strings.Contains(terminal[0].ErrorMessage, why) {
				t.Fatalf("want %q: %v reports=%+v", why, err, terminal)
			}
			if len(spec.StorageTargets) > 0 && (len(terminal[0].StorageUploadResults) != 1 || terminal[0].StorageUploadResults[0].Status != "failed") {
				t.Fatal("missing per-target failure")
			}
		})
	}
}

func TestAgentLogsReportingErrorsAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	attempts := 0
	a := flowAgent(t, func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() != nil {
			t.Error("finalization inherited canceled context")
		}
		attempts++
		return flowReply(503, nil)
	})
	core, logs := observer.New(zap.WarnLevel)
	a.SetLogger(zap.New(core))
	a.executor.reportRestoreFailure(ctx, 4, "cancelled")
	a.submitCommandResult(ctx, 9, false, "cancelled", nil)
	if attempts != 4 || logs.FilterMessage("report restore failure to master failed").Len() != 1 || logs.FilterMessage("submit agent command result failed").Len() != 1 {
		t.Fatalf("attempts=%d logs=%+v", attempts, logs.All())
	}
	a.executor.appendLog(t.Context(), 1, "backup")
	a.executor.appendRestoreLog(t.Context(), 2, "restore")
	newRecordLogger(t.Context(), a.client, a.logger, 1).WriteLine("backup")
	newRestoreLogger(t.Context(), a.client, a.logger, 2).WriteLine("restore")
	if n := logs.FilterLevelExact(zap.WarnLevel).Len(); n != 4 {
		t.Fatalf("wanted four log delivery warnings; got %d", n)
	}
}
