package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// filepath.Walk has captured FileInfo when the callback checks its context.
// Change the source at that point without relying on a timer or a large file.
type repositoryResizeContext struct {
	context.Context
	once   sync.Once
	resize func()
}

func (c *repositoryResizeContext) Err() error {
	c.once.Do(c.resize)
	return c.Context.Err()
}

func TestRepositoryPlanRejectsSourceSizeChanges(t *testing.T) {
	for _, tc := range []struct{ name, content string }{
		{"grew", "abcdef"},
		{"shrank", "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			src := filepath.Join(dir, "live.log")
			diffWrite(t, src, "abc")
			ctx := &repositoryResizeContext{Context: t.Context(), resize: func() {
				diffWrite(t, src, tc.content)
			}}
			task := TaskSpec{SourcePath: src, TempDir: dir, Compression: "none"}
			plan, err := NewRepositoryStore(nil).BuildPlan(ctx, task, NopLogWriter{})
			if plan != nil || err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("expected size change error, got %v", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != "live.log" {
				t.Fatalf("unexpected files after scan failure: %v, %v", files, err)
			}
		})
	}
}

func TestRepositoryVerifyCountsRepeatedChunksPerFile(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	src := filepath.Join(dir, "data")
	diffWrite(t, src, "abcabc")
	store := NewRepositoryStore(nil)
	store.chunker = &contentDefinedChunker{minSize: 3, avgSize: 3, maxSize: 3}
	provider := newMemoryRepositoryProvider()
	task := TaskSpec{ID: 1, SourcePath: src, TempDir: dir, Compression: "none", StartedAt: time.Now()}
	plan, err := store.BuildPlan(ctx, task, NopLogWriter{})
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	key := store.SnapshotKey(task.ID, 1, task.StartedAt)
	result, err := store.Upload(ctx, provider, plan, key)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := store.Verify(ctx, provider, key, result.Checksum)
	if err != nil || verified.Chunks != 1 || verified.Bytes != 3 || result.LogicalSize != 6 {
		t.Fatalf("repeated chunk verification: %+v, %v", verified, err)
	}
	// Simulate an older snapshot with a valid checksum but incorrect metadata.
	for _, size := range []int64{3, 7} {
		plan.snapshot.Entries[0].Size = size
		data, err := store.encodeSnapshot(plan.snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.Upload(ctx, key, bytes.NewReader(data), int64(len(data)), nil); err != nil {
			t.Fatal(err)
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256(data))
		if _, err := store.Verify(ctx, provider, key, checksum); err == nil || !strings.Contains(err.Error(), "size") {
			t.Fatalf("expected size error for declared size %d, got %v", size, err)
		}
	}
}

func TestRepositoryUploadRepairsUnavailablePack(t *testing.T) {
	for _, damage := range []string{"missing", "truncated"} {
		t.Run(damage, func(t *testing.T) {
			ctx := t.Context()
			dir := t.TempDir()
			src := filepath.Join(dir, "data")
			diffWrite(t, src, "abc")
			store := NewRepositoryStore(nil)
			provider := newMemoryRepositoryProvider()
			task := TaskSpec{ID: 1, SourcePath: src, TempDir: dir, Compression: "none", StartedAt: time.Now()}
			plan, err := store.BuildPlan(ctx, task, NopLogWriter{})
			if err != nil {
				t.Fatal(err)
			}
			defer plan.Close()
			first, err := store.Upload(ctx, provider, plan, store.SnapshotKey(task.ID, 1, task.StartedAt))
			if err != nil {
				t.Fatal(err)
			}
			packs, err := provider.List(ctx, repositoryPackPrefix)
			if err != nil || len(packs) != 1 {
				t.Fatalf("expected one pack, got %v, %v", packs, err)
			}
			if damage == "missing" {
				err = provider.Delete(ctx, packs[0].Key)
			} else {
				err = provider.Upload(ctx, packs[0].Key, strings.NewReader("ab"), 2, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.Verify(ctx, provider, first.SnapshotKey, first.Checksum); err == nil {
				t.Fatal("unavailable pack still verified")
			}
			second, err := store.Upload(ctx, provider, plan, store.SnapshotKey(task.ID, 2, task.StartedAt))
			if err != nil {
				t.Fatal(err)
			}
			if second.NewChunks != 1 || second.ReusedBytes != 0 {
				t.Fatalf("reused an unavailable pack: %+v", second)
			}
			for _, snapshot := range []*RepositoryUploadResult{first, second} {
				if _, err := store.Verify(ctx, provider, snapshot.SnapshotKey, snapshot.Checksum); err != nil {
					t.Fatalf("verify after repair: %v", err)
				}
			}
		})
	}
}

func TestRepositorySnapshotSizeLimit(t *testing.T) {
	for _, size := range []int64{repositoryMaxSnapshot - 1, repositoryMaxSnapshot, repositoryMaxSnapshot + 1} {
		err := checkRepositorySnapshotSize("snapshot", size)
		if (err != nil) != (size > repositoryMaxSnapshot) {
			t.Fatalf("snapshot size %d: %v", size, err)
		}
	}
}
