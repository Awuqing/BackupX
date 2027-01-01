package backint

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"backupx/server/internal/storage"
)

func TestBackintRejectsUnreadableConfigurationAndCatalog(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if _, err := LoadConfigFile(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing config: %v", err)
	}
	if _, err := ParseConfig(iotest.ErrReader(io.ErrUnexpectedEOF)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("broken config stream: %v", err)
	}
	for _, line := range []string{"", "STORAGE_CONFIG = {", "STORAGE_CONFIG_JSON = " + missing} {
		if _, err := ParseConfig(strings.NewReader("STORAGE_TYPE = local_disk\n" + line)); err == nil {
			t.Fatalf("accepted unavailable storage config %q", line)
		}
	}
	cfg, err := ParseConfig(strings.NewReader("unused line\nCOMPRESS = off\nSTORAGE_TYPE = local_disk\nSTORAGE_CONFIG = {}\n"))
	if err != nil || cfg.Compress {
		t.Fatalf("explicit compression setting: %+v, %v", cfg, err)
	}
	if _, err := NewAgent(t.Context(), &Config{StorageType: "unknown"}); err == nil {
		t.Fatal("accepted an unregistered storage provider")
	}
	cfg.StorageConfig = map[string]any{"basePath": dir}
	cfg.CatalogDB = filepath.Join(missing, "catalog.db")
	if _, err := NewAgent(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "open catalog") {
		t.Fatalf("unusable catalog: %v", err)
	}
	if err := (&Agent{}).Close(); err != nil {
		t.Fatal(err)
	}
	if err := (&Catalog{}).Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBackintInputFailuresStopBeforeProcessing(t *testing.T) {
	a, dir := newTestAgent(t, false)
	ctx := t.Context()
	in := filepath.Join(dir, "in")
	out := filepath.Join(dir, "out")
	if err := a.Run(ctx, FunctionBackup, in, out); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing input: %v", err)
	}
	if err := os.WriteFile(in, []byte("#NULL\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(ctx, FunctionInquire, in, dir); err == nil {
		t.Fatal("accepted a directory as response file")
	}
	if err := a.Run(ctx, "unknown", in, out); err == nil {
		t.Fatal("accepted unknown function")
	}
	for name, run := range map[string]func(context.Context, io.Reader, io.Writer) error{
		"backup": a.runBackup, "inquire": a.runInquire, "restore": a.runRestore, "delete": a.runDelete,
	} {
		var response strings.Builder
		if err := run(ctx, iotest.ErrReader(io.ErrClosedPipe), &response); !errors.Is(err, io.ErrClosedPipe) || response.Len() != 0 {
			t.Errorf("%s: %q, %v", name, response.String(), err)
		}
	}
	for _, tc := range []struct {
		fn      Function
		request string
	}{
		{FunctionBackup, "\n#PIPE\n"},
		{FunctionRestore, "\nno-target\n"},
		{FunctionDelete, "\n#EBID\n"},
	} {
		if err := os.WriteFile(in, []byte(tc.request), 0600); err != nil {
			t.Fatal(err)
		}
		if err := a.Run(ctx, tc.fn, in, out); err == nil {
			t.Errorf("%s: malformed request accepted", tc.fn)
		}
		if data, err := os.ReadFile(out); err != nil || len(data) != 0 {
			t.Fatalf("malformed input produced %q, %v", data, err)
		}
	}
}

func TestBackintMixedBatchKeepsIndependentResults(t *testing.T) {
	a, dir := newTestAgent(t, false)
	a.cfg.KeyPrefix = ""
	ctx := t.Context()
	src, dst := filepath.Join(dir, "part 1"), filepath.Join(dir, "part 2")
	missing := filepath.Join(dir, "missing")
	if err := os.WriteFile(src, []byte("volume"), 0600); err != nil {
		t.Fatal(err)
	}
	// 用预先创建的普通文件模拟由 SAP 持有的输入输出端，避免依赖平台管道。
	if err := os.WriteFile(dst, nil, 0600); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	request := "#PIPE " + quote(missing) + "\n#PIPE " + quote(src) + "\n"
	if err := a.runBackup(ctx, strings.NewReader(request), &output); err != nil {
		t.Fatal(err)
	}
	entries, err := a.catalog.List()
	if err != nil || len(entries) != 1 {
		t.Fatalf("catalog: %v, %v", entries, err)
	}
	e := entries[0]
	id := e.EBID
	if id == "" || e.Size != -1 || e.ObjectKey != id+".bin" || e.SourcePath != src {
		t.Fatalf("pipe entry: %+v", e)
	}
	if output.String() != "#ERROR "+quote(missing)+"\n#SAVED "+id+" "+quote(src)+"\n" {
		t.Fatalf("mixed backup response: %q", output.String())
	}
	output.Reset()
	if err := a.runInquire(ctx, strings.NewReader("\n#EBID "+id+"\n"), &output); err != nil || output.String() != "#BACKUP "+quote(id)+"\n" {
		t.Fatalf("inquiry: %q, %v", output.String(), err)
	}
	output.Reset()
	request = "#PIPE " + id + " " + quote(missing) + "\n#PIPE " + id + " " + quote(dst) + "\n"
	if err := a.runRestore(ctx, strings.NewReader(request), &output); err != nil || output.String() != "#ERROR "+quote(missing)+"\n#RESTORED "+quote(id)+" "+quote(dst)+"\n" {
		t.Fatalf("restore: %q, %v", output.String(), err)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "volume" {
		t.Fatalf("restored %q, %v", data, err)
	}
	output.Reset()
	if err := a.runDelete(ctx, strings.NewReader("absent\n"+id+"\n"), &output); err != nil || output.String() != "#ERROR \"absent\"\n#DELETED "+quote(id)+"\n" {
		t.Fatalf("delete: %q, %v", output.String(), err)
	}
}

type backintFaultProvider struct{ storage.StorageProvider }

func (backintFaultProvider) Upload(context.Context, string, io.Reader, int64, map[string]string) error {
	return io.ErrShortWrite
}

func (p backintFaultProvider) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	switch key {
	case "broken.gz":
		return io.NopCloser(strings.NewReader("invalid header")), nil
	case "short":
		return io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF)), nil
	}
	return nil, os.ErrNotExist
}

func TestBackintTransferFailuresAreNotReportedAsSuccessful(t *testing.T) {
	a, dir := newTestAgent(t, false)
	ctx := t.Context()
	a.provider = backintFaultProvider{a.provider}
	path := filepath.Join(dir, "volume")
	if _, err := a.handleBackupOne(ctx, BackupRequest{Path: path}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing input: %v", err)
	}
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if id, err := a.handleBackupOne(ctx, BackupRequest{Path: path}); id != "" || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("upload: %q, %v", id, err)
	}
	if rows, err := a.catalog.List(); err != nil || len(rows) != 0 {
		t.Fatalf("failed upload was catalogued: %v, %v", rows, err)
	}
	for _, key := range []string{"missing", "broken.gz", "short"} {
		if err := a.catalog.Put(CatalogEntry{EBID: key, ObjectKey: key}); err != nil {
			t.Fatal(err)
		}
		var output strings.Builder
		err := a.runRestore(ctx, strings.NewReader(key+" "+quote(path)+"\n"), &output)
		if err != nil || output.String() != "#ERROR "+quote(path)+"\n" {
			t.Fatalf("%s: %q, %v", key, output.String(), err)
		}
		if key != "short" {
			if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
				t.Fatalf("input rejected after truncating destination: %q, %v", data, err)
			}
		}
	}
}

func TestBackintCatalogErrorsAreDistinctFromMissingEntries(t *testing.T) {
	a, dir := newTestAgent(t, false)
	ctx := t.Context()
	if err := a.catalog.Put(CatalogEntry{}); err == nil {
		t.Fatal("accepted entry without an EBID")
	}
	if err := a.catalog.Close(); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	if err := a.runInquire(ctx, strings.NewReader("#NULL\nid\n"), &output); err != nil || output.String() != "#ERROR \"#NULL\"\n#ERROR \"id\"\n" {
		t.Fatalf("closed catalog: %q, %v", output.String(), err)
	}
	path := filepath.Join(dir, "source")
	if err := os.WriteFile(path, []byte("snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	if id, err := a.handleBackupOne(ctx, BackupRequest{Path: path}); id != "" || err == nil || !strings.Contains(err.Error(), "catalog put") {
		t.Fatalf("catalog write failure: %q %v", id, err)
	}
	if err := a.handleRestoreOne(ctx, RestoreRequest{EBID: "id", Path: path}); err == nil || !strings.Contains(err.Error(), "catalog get") {
		t.Fatalf("catalog restore failure: %v", err)
	}
	if err := a.handleDeleteOne(ctx, DeleteRequest{EBID: "id"}); err == nil || !strings.Contains(err.Error(), "catalog get") {
		t.Fatalf("catalog delete failure: %v", err)
	}
}
