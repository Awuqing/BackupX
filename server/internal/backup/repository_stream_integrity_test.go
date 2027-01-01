package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type shortRepositoryDestination struct{}

func (shortRepositoryDestination) Write(data []byte) (int, error) { return len(data) - 1, nil }

func newStreamPlan(t *testing.T) (*RepositoryStore, *RepositoryPlan) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "site")
	diffWrite(t, filepath.Join(src, "data"), "abcdef")
	store := NewRepositoryStore(nil)
	store.chunker = &contentDefinedChunker{minSize: 3, avgSize: 3, maxSize: 3}
	plan, err := store.BuildPlan(t.Context(), TaskSpec{ID: 4, SourcePath: src, TempDir: t.TempDir(), StartedAt: time.Now(), Compression: "gzip"}, nil)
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

type rejectPackUpload struct{ *memoryRepositoryProvider }

func (p rejectPackUpload) Upload(ctx context.Context, key string, r io.Reader, n int64, metadata map[string]string) error {
	if strings.HasPrefix(key, repositoryPackPrefix) {
		return os.ErrPermission
	}
	return p.memoryRepositoryProvider.Upload(ctx, key, r, n, metadata)
}

func TestRepositoryChunkStreamValidatesDestinationBeforeContinuing(t *testing.T) {
	store, plan := newStreamPlan(t)
	provider := newMemoryRepositoryProvider()
	ctx := t.Context()
	key := store.SnapshotKey(4, 1, time.Now())
	if _, err := store.Upload(ctx, provider, plan, key); err != nil {
		t.Fatal(err)
	}
	locations, err := store.loadIndex(ctx, provider)
	if err != nil {
		t.Fatal(err)
	}
	entry := plan.snapshot.Entries[1]
	if len(entry.Chunks) != 2 {
		t.Fatal("fixture must span two chunks")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.writeEntry(cancelled, provider, entry, locations, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled stream: %v", err)
	}
	if err := store.writeEntry(ctx, provider, entry, locations, shortRepositoryDestination{}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short destination: %v", err)
	}
	limit := limitedArchiveWriter(3)
	if err := store.writeEntry(ctx, provider, entry, locations, &limit); !errors.Is(err, io.ErrClosedPipe) || limit != 0 {
		t.Fatalf("destination failed on second chunk: %v, remaining %d", err, limit)
	}
	for _, tc := range []struct {
		size int64
		want string
	}{{5, "abc"}, {7, "abcdef"}} {
		entry.Size = tc.size
		var out bytes.Buffer
		if err := store.writeEntry(ctx, provider, entry, locations, &out); err == nil || out.String() != tc.want {
			t.Fatalf("size %d: output %q, err %v", tc.size, out.String(), err)
		}
	}
	id := entry.Chunks[0]
	location := locations[id]
	provider.objects[location.Pack][location.Offset] ^= 1
	if _, err := store.readChunk(ctx, provider, id, locations); err == nil {
		t.Fatal("accepted a corrupted compressed block")
	}
}

func TestRepositoryMultiPackRetryAndSharedSnapshotPruning(t *testing.T) {
	store, plan := newStreamPlan(t)
	store.packSize = 1 // 每个非空块都必须独占一个 pack。
	provider := newMemoryRepositoryProvider()
	ctx := t.Context()
	key := store.SnapshotKey(4, 1, time.Now())
	fault := rejectPackUpload{provider}
	if _, err := store.Upload(ctx, fault, plan, key); !errors.Is(err, os.ErrPermission) || len(provider.objects) != 0 {
		t.Fatalf("first pack failure: %v, %d objects", err, len(provider.objects))
	}
	first, err := store.Upload(ctx, provider, plan, key)
	if err != nil || first.NewChunks != 2 {
		t.Fatalf("retry: %+v %v", first, err)
	}
	packs, err := provider.List(ctx, repositoryPackPrefix)
	if err != nil || len(packs) != 2 {
		t.Fatalf("packs: %+v %v", packs, err)
	}
	other := store.SnapshotKey(4, 2, time.Now())
	second, err := store.Upload(ctx, provider, plan, other)
	if err != nil || second.NewChunks != 0 || second.ReusedBytes != 6 {
		t.Fatalf("deduplication: %+v %v", second, err)
	}
	if result, err := store.Prune(ctx, provider); err != nil || *result != (RepositoryPruneResult{}) {
		t.Fatalf("live snapshots pruned: %+v, %v", result, err)
	}
	if err := provider.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	store.packSize = 0
	if _, err := store.Verify(ctx, provider, other, second.Checksum); err != nil {
		t.Fatalf("remaining snapshot no longer readable: %v", err)
	}
	if err := provider.Delete(ctx, other); err != nil {
		t.Fatal(err)
	}
	result, err := store.Prune(ctx, provider)
	if err != nil || result.DeletedIndexes != 2 || result.DeletedPacks != 2 || result.ReclaimedBytes != packs[0].Size+packs[1].Size || len(provider.objects) != 0 {
		t.Fatalf("shared pack cleanup: %+v, %v", result, err)
	}
	if result, err := store.Prune(ctx, provider); err != nil || *result != (RepositoryPruneResult{}) {
		t.Fatalf("repeat cleanup: %+v, %v", result, err)
	}

	t.Run("missing pack", func(t *testing.T) {
		store, plan := newStreamPlan(t)
		store.packSize = 1
		p := newMemoryRepositoryProvider()
		ctx := t.Context()
		if _, err := store.Upload(ctx, p, plan, key); err != nil {
			t.Fatal(err)
		}
		packs, err := p.List(ctx, repositoryPackPrefix)
		if err != nil || len(packs) != 2 {
			t.Fatalf("packs: %v, %v", packs, err)
		}
		for _, name := range []string{key, packs[0].Key} {
			if err := p.Delete(ctx, name); err != nil {
				t.Fatal(err)
			}
		}
		// 部分后端删除已丢失的对象时会报告不存在，此时再次清理应当收敛。
		result, err := store.Prune(ctx, p)
		if err == nil {
			if result.DeletedIndexes != 2 || result.DeletedPacks != 1 || result.ReclaimedBytes != packs[1].Size {
				t.Fatalf("stale index totals: %+v", result)
			}
		} else if !strings.Contains(err.Error(), "object "+packs[0].Key+" not found") {
			t.Fatal(err)
		}
		if _, err := store.Prune(ctx, p); err != nil || len(p.objects) != 0 {
			t.Fatalf("stale index cleanup: %v, %d objects", err, len(p.objects))
		}
	})
}

func TestRepositoryPlanAndPackFailuresLeaveNoPublishedSnapshot(t *testing.T) {
	store, plan := newStreamPlan(t)
	ctx := t.Context()
	p := newMemoryRepositoryProvider()
	key := store.SnapshotKey(4, 1, time.Now())
	for name, change := range map[string]func(*RepositoryPlan){
		"invalid date":           func(copy *RepositoryPlan) { copy.snapshot.CreatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) },
		"unavailable key":        func(copy *RepositoryPlan) { copy.snapshot.Encrypted = true },
		"invalid compression":    func(copy *RepositoryPlan) { copy.snapshot.Compression = "unknown" },
		"missing pack directory": func(copy *RepositoryPlan) { copy.tempDir = filepath.Join(copy.tempDir, "missing") },
	} {
		t.Run(name, func(t *testing.T) {
			provider := newMemoryRepositoryProvider()
			copy := *plan
			change(&copy)
			if _, err := store.Upload(ctx, provider, &copy, key); err == nil {
				t.Fatal("invalid plan succeeded")
			}
			if _, published := provider.objects[key]; published {
				t.Fatal("failed plan published a snapshot")
			}
			// 编码失败时可能已写入尚未引用的分块，清理后不得留下对象。
			if _, err := store.Prune(ctx, provider); err != nil || len(provider.objects) != 0 {
				t.Fatalf("failed plan cleanup: %v, %d objects", err, len(provider.objects))
			}
		})
	}
	f, err := os.Open(plan.spoolPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.uploadMissingChunks(ctx, p, plan, f, nil); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("closed spool: %v", err)
	}
	for _, path := range []string{plan.tempDir, filepath.Join(plan.tempDir, "absent")} {
		if _, _, _, err := store.uploadPack(ctx, p, path, nil); err == nil || len(p.objects) != 0 {
			t.Fatalf("invalid pack %s: %v", path, err)
		}
	}
	if _, err := store.encodeChunk([]byte("test"), "none", true, "id"); err == nil {
		t.Fatal("encrypted upload without key")
	}
	keyed := NewRepositoryStore(make([]byte, 32))
	if _, err := keyed.decodeChunk([]byte("short"), repositoryChunkLocation{Encrypted: true}, "id"); err == nil || !strings.Contains(err.Error(), "too short") {
		t.Fatalf("truncated encrypted block: %v", err)
	}
}

func TestRepositoryRestoreDirectoryCollisionsPreserveExistingFile(t *testing.T) {
	store, plan := newStreamPlan(t)
	p := newMemoryRepositoryProvider()
	ctx := t.Context()
	key := store.SnapshotKey(4, 1, time.Now())
	result, err := store.Upload(ctx, p, plan, key)
	if err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	path := filepath.Join(target, "site")
	diffWrite(t, path, "existing")
	for _, task := range []TaskSpec{
		{RestoreTargetPath: target},
		{RestoreTargetPath: target, NewDirectoryOnly: true},
		{RestoreTargetPath: filepath.Join(path, "nested")},
	} {
		if err := store.Restore(ctx, p, key, result.Checksum, task, nil); err == nil {
			t.Fatalf("accepted target collision: %s", task.RestoreTargetPath)
		}
		diffAssertContent(t, path, "existing")
	}
}
