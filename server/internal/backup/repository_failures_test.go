package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/storage"
)

func repositoryFixture(t *testing.T) (*RepositoryStore, *RepositoryPlan) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "site")
	diffWrite(t, filepath.Join(src, "data"), "abcdef")
	store := NewRepositoryStore(nil)
	store.chunker = &contentDefinedChunker{minSize: 3, avgSize: 3, maxSize: 3}
	plan, err := store.BuildPlan(t.Context(), TaskSpec{ID: 4, SourcePath: src, TempDir: dir, StartedAt: time.Now(), Compression: "gzip"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := plan.Close(); err != nil {
			t.Error(err)
		}
	})
	return store, plan
}

func TestRepositoryRejectsInconsistentSourceAndSpool(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "file")
	diffWrite(t, src, "abc")
	store := NewRepositoryStore(nil)
	for name, task := range map[string]TaskSpec{
		"empty":       {},
		"temp file":   {SourcePath: src, TempDir: src},
		"missing":     {SourcePath: filepath.Join(dir, "missing"), TempDir: dir},
		"compression": {SourcePath: src, TempDir: dir, Compression: "other"},
		"missing key": {SourcePath: src, TempDir: dir, Encrypt: true},
		"duplicate":   {SourcePaths: []string{src, src}, TempDir: dir},
	} {
		t.Run(name, func(t *testing.T) {
			if plan, err := store.BuildPlan(t.Context(), task, nil); err == nil {
				plan.Close()
				t.Fatal("accepted invalid source")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := store.BuildPlan(ctx, TaskSpec{SourcePath: src, TempDir: dir}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled plan: %v", err)
	}

	store, plan := repositoryFixture(t)
	p := newMemoryRepositoryProvider()
	if err := os.Truncate(plan.spoolPath, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Upload(t.Context(), p, plan, "snapshot"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("short spool: %v", err)
	}
	if err := plan.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Upload(t.Context(), p, plan, "snapshot"); err == nil {
		t.Fatal("uploaded a closed plan")
	}
	if _, err := store.Upload(t.Context(), p, nil, "snapshot"); err == nil {
		t.Fatal("uploaded a nil plan")
	}
	if len(p.objects) != 0 {
		t.Fatalf("unexpected objects: %d", len(p.objects))
	}
}

// Hide range support to exercise the streaming path and interrupt individual
// storage operations independently, without mutating the stored snapshot.
type repositoryTransport struct {
	storage.StorageProvider
	operation, prefix string
}

func (p repositoryTransport) fail(op, key string) bool {
	return op == p.operation && strings.HasPrefix(key, p.prefix)
}
func (p repositoryTransport) List(ctx context.Context, prefix string) ([]storage.ObjectInfo, error) {
	if p.fail("list", prefix) {
		return nil, os.ErrPermission
	}
	return p.StorageProvider.List(ctx, prefix)
}
func (p repositoryTransport) Upload(ctx context.Context, key string, r io.Reader, n int64, m map[string]string) error {
	if p.fail("upload", key) {
		return os.ErrPermission
	}
	return p.StorageProvider.Upload(ctx, key, r, n, m)
}
func (p repositoryTransport) Delete(ctx context.Context, key string) error {
	if p.fail("delete", key) {
		return os.ErrPermission
	}
	return p.StorageProvider.Delete(ctx, key)
}

type failingRepositoryBody struct {
	io.ReadCloser
	read, close bool
}

func (b failingRepositoryBody) Read(dst []byte) (int, error) {
	if b.read {
		return 0, os.ErrPermission
	}
	return b.ReadCloser.Read(dst)
}
func (b failingRepositoryBody) Close() error {
	err := b.ReadCloser.Close()
	if b.close {
		return errors.Join(err, os.ErrPermission)
	}
	return err
}
func (p repositoryTransport) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	if p.fail("download", key) {
		return nil, os.ErrPermission
	}
	body, err := p.StorageProvider.Download(ctx, key)
	if err != nil {
		return nil, err
	}
	return failingRepositoryBody{body, p.fail("read", key), p.fail("close", key)}, nil
}

func TestRepositoryFailedPublicationCanRetry(t *testing.T) {
	ctx := t.Context()
	store, plan := repositoryFixture(t)
	for _, prefix := range []string{repositoryPackPrefix, repositoryIndexPrefix, repositorySnapshotRoot} {
		t.Run(filepath.Base(prefix), func(t *testing.T) {
			p := newMemoryRepositoryProvider()
			key := store.SnapshotKey(4, 1, time.Now())
			_, err := store.Upload(ctx, repositoryTransport{p, "upload", prefix}, plan, key)
			if !errors.Is(err, os.ErrPermission) {
				t.Fatalf("publication error: %v", err)
			}
			if _, exists := p.objects[key]; exists {
				t.Fatal("failed backup published a snapshot")
			}
			if prefix != repositorySnapshotRoot && len(p.objects) != 0 {
				t.Fatal("pack or index leaked before commit")
			}
			entries, err := os.ReadDir(plan.tempDir)
			if err != nil || len(entries) != 1 || entries[0].Name() != "chunks.spool" {
				t.Fatalf("temporary files %v, %v", entries, err)
			}
			result, err := store.Upload(ctx, p, plan, key)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = store.Verify(ctx, p, key, result.Checksum); err != nil {
				t.Fatalf("retry produced unreadable snapshot: %v", err)
			}
		})
	}
}

func TestRepositorySnapshotTransportErrorsArePropagated(t *testing.T) {
	ctx := t.Context()
	store, plan := repositoryFixture(t)
	p := newMemoryRepositoryProvider()
	key := store.SnapshotKey(4, 1, time.Now())
	result, err := store.Upload(ctx, p, plan, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{repositorySnapshotRoot, repositoryIndexPrefix, repositoryPackPrefix} {
		for _, op := range []string{"download", "read", "close", "list"} {
			t.Run(filepath.Base(prefix)+"/"+op, func(t *testing.T) {
				failed := repositoryTransport{p, op, prefix}
				wantFailure := func(action string, err error) {
					t.Helper()
					if !errors.Is(err, os.ErrPermission) {
						t.Fatalf("%s: %v", action, err)
					}
				}
				if op == "list" || prefix != repositoryPackPrefix {
					_, err := store.Prune(ctx, failed)
					wantFailure("prune", err)
				}
				if op == "list" && prefix == repositorySnapshotRoot {
					return
				}
				_, err := store.Verify(ctx, failed, key, result.Checksum)
				wantFailure("verify", err)
				wantFailure("export", store.ExportTar(ctx, failed, key, result.Checksum, filepath.Join(t.TempDir(), "backup.tar")))
				if op == "list" || prefix == repositoryIndexPrefix {
					_, err = store.Upload(ctx, failed, plan, key)
					wantFailure("upload", err)
					wantFailure("restore", store.Restore(ctx, failed, key, result.Checksum, TaskSpec{RestoreTargetPath: t.TempDir()}, nil))
				}
			})
		}
	}
	if _, err := store.Verify(ctx, p, key, result.Checksum); err != nil {
		t.Fatal(err)
	}
}

func TestRepositoryPruneResumesAfterStorageFailure(t *testing.T) {
	store, plan := repositoryFixture(t)
	ctx := t.Context()
	if _, err := store.Prune(ctx, nil); err == nil {
		t.Fatal("missing provider")
	}
	for _, prefix := range []string{repositoryIndexPrefix, repositoryPackPrefix} {
		t.Run(filepath.Base(prefix), func(t *testing.T) {
			p := newMemoryRepositoryProvider()
			key := store.SnapshotKey(4, 1, time.Now())
			if _, err := store.Upload(ctx, p, plan, key); err != nil {
				t.Fatal(err)
			}
			if err := p.Delete(ctx, key); err != nil {
				t.Fatal(err)
			}
			failed := repositoryTransport{p, "delete", prefix}
			if _, err := store.Prune(ctx, failed); !errors.Is(err, os.ErrPermission) {
				t.Fatalf("prune: %v", err)
			}
			if _, err := store.Prune(ctx, failed); !errors.Is(err, os.ErrPermission) {
				t.Fatalf("repeat prune: %v", err)
			}
			result, err := store.Prune(ctx, p)
			if err != nil || result.DeletedPacks != 1 || result.ReclaimedBytes <= 0 || len(p.objects) != 0 {
				t.Fatalf("prune retry %+v, %v", result, err)
			}
		})
	}
}

func TestRepositoryTarStreamingExport(t *testing.T) {
	store, plan := repositoryFixture(t)
	ctx := t.Context()
	plan.snapshot.Entries = append(plan.snapshot.Entries, repositoryEntry{Path: "site/latest", Kind: "symlink", LinkTarget: "data", Mode: 0o777})
	p := repositoryTransport{StorageProvider: newMemoryRepositoryProvider()}
	key := store.SnapshotKey(4, 1, time.Now())
	result, err := store.Upload(ctx, p, plan, key)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.tar")
	for _, sum := range []string{"", "invalid"} {
		if err := store.ExportTar(ctx, p, key, sum, out); err == nil {
			t.Fatal("export accepted invalid checksum")
		}
		if _, err := store.Verify(ctx, p, key, sum); err == nil {
			t.Fatal("verify accepted invalid checksum")
		}
	}
	if err := store.ExportTar(ctx, p, key, result.Checksum, t.TempDir()); err == nil {
		t.Fatal("exported to directory")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.ExportTar(cancelled, p, key, result.Checksum, out); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel export: %v", err)
	}
	if _, err := store.Verify(cancelled, p, key, result.Checksum); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel verify: %v", err)
	}
	if err := store.Restore(cancelled, p, key, result.Checksum, TaskSpec{RestoreTargetPath: t.TempDir()}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel restore: %v", err)
	}
	if err := store.ExportTar(ctx, p, key, result.Checksum, out); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for _, name := range []string{"site/", "site/data", "site/latest"} {
		h, err := tr.Next()
		if err != nil || h.Name != name {
			t.Fatalf("expected %s, got %+v, %v", name, h, err)
		}
		switch name {
		case "site/":
			if h.Typeflag != tar.TypeDir {
				t.Errorf("directory type %d", h.Typeflag)
			}
		case "site/data":
			data, err := io.ReadAll(tr)
			if err != nil || string(data) != "abcdef" {
				t.Fatalf("exported data %q, %v", data, err)
			}
		case "site/latest":
			if h.Typeflag != tar.TypeSymlink || h.Linkname != "data" {
				t.Fatalf("link %+v", h)
			}
		}
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("trailing entry: %v", err)
	}
}

func TestRepositoryUnreadableSnapshotBlocksPruning(t *testing.T) {
	ctx := t.Context()
	store := NewRepositoryStore(nil)
	p := newMemoryRepositoryProvider()
	key := store.SnapshotKey(4, 1, time.Now())
	const orphan = repositoryPackPrefix + "/orphan.pack"
	if err := p.Upload(ctx, orphan, strings.NewReader("pack"), 4, nil); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		"{",
		"{\"version\":5}",
		"{\"version\":1,\"data\":[]}",
		"{\"version\":1,\"data\":{\"version\":2}}",
		"{\"version\":1,\"data\":{\"version\":1,\"encrypted\":true}}",
		"{\"version\":1,\"encrypted\":true,\"ciphertext\":\"!\"}",
		"{\"version\":1,\"encrypted\":true,\"ciphertext\":\"YQ\"}",
	} {
		if err := p.Upload(ctx, key, strings.NewReader(s), int64(len(s)), nil); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Prune(ctx, p); err == nil {
			t.Errorf("pruned despite unreadable snapshot %s", s)
		}
		if string(p.objects[orphan]) != "pack" {
			t.Fatal("removed pack despite incomplete live set")
		}
	}
}

func TestRepositoryInvalidSnapshotEntryShapes(t *testing.T) {
	store := NewRepositoryStore(nil)
	if store.validateSnapshot(nil) == nil {
		t.Fatal("accepted nil snapshot")
	}
	for _, snapshot := range []repositorySnapshot{
		{}, {Version: 1, Compression: "unsupported"},
	} {
		if store.validateSnapshot(&snapshot) == nil {
			t.Fatalf("accepted %+v", snapshot)
		}
	}
	for _, entry := range []repositoryEntry{
		{Path: "a", Kind: "directory", Size: -1},
		{Path: "a", Kind: "directory", LinkTarget: "b"},
		{Path: "a", Kind: "symlink"},
		{Path: "a", Kind: "file", Size: 3},
		{Path: "a", Kind: "file", Size: 3, Chunks: []string{"bad"}},
		{Path: "a", Kind: "unknown"},
	} {
		s := repositorySnapshot{Version: 1, Compression: "none", Entries: []repositoryEntry{entry}}
		if err := store.validateSnapshot(&s); err == nil {
			t.Errorf("accepted %+v", entry)
		}
	}
	entry := repositoryEntry{Path: "a", Kind: "directory"}
	if err := store.validateSnapshot(&repositorySnapshot{Version: 1, Compression: "none", Entries: []repositoryEntry{entry, entry}}); err == nil {
		t.Fatal("accepted duplicate paths")
	}
}

func TestRepositoryInvalidIndexAndChunkData(t *testing.T) {
	ctx := t.Context()
	store := NewRepositoryStore(nil)
	p := newMemoryRepositoryProvider()
	if _, err := store.readIndexSegment(ctx, p, "other.json"); err == nil {
		t.Fatal("accepted non-repository index")
	}
	key := fmt.Sprintf("%s/%x.json", repositoryIndexPrefix, sha256.Sum256([]byte("pack")))
	for _, body := range []string{"{", "{}"} {
		if err := p.Upload(ctx, key, strings.NewReader(body), int64(len(body)), nil); err != nil {
			t.Fatal(err)
		}
		if _, err := store.readIndexSegment(ctx, p, key); err == nil {
			t.Fatal("accepted invalid index")
		}
	}
	for _, codec := range []string{"gzip", "zstd", "unknown"} {
		if _, err := store.decodeChunk([]byte("invalid"), repositoryChunkLocation{Compression: codec, PlainSize: 1}, "chunk"); err == nil {
			t.Errorf("invalid %s chunk decoded", codec)
		}
	}
	if _, err := store.encodeChunk([]byte("test"), "unsupported", false, "chunk"); err == nil {
		t.Fatal("encoded invalid codec")
	}
	raw := []byte("content")
	encoded, err := store.encodeChunk(raw, "gzip", false, "chunk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.decodeChunk(encoded[:len(encoded)-1], repositoryChunkLocation{Compression: "gzip", PlainSize: int64(len(raw))}, "chunk"); err == nil {
		t.Fatal("accepted truncated gzip chunk")
	}
	if err := p.Upload(ctx, "pack", bytes.NewReader(raw), int64(len(raw)), nil); err != nil {
		t.Fatal(err)
	}
	for _, location := range []repositoryChunkLocation{
		{Pack: "pack", Offset: 99, Length: 1, PlainSize: 1, Compression: "none"},
		{Pack: "pack", Length: 99, PlainSize: 1, Compression: "none"},
		{Pack: "pack", Length: 3, PlainSize: 2, Compression: "none"},
		{Pack: "pack", Length: 3, PlainSize: 3, Compression: "none"},
	} {
		if _, err := store.readChunk(ctx, repositoryTransport{StorageProvider: p}, "chunk", map[string]repositoryChunkLocation{"chunk": location}); err == nil {
			t.Errorf("accepted bad range %+v", location)
		}
	}
}
