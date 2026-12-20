package service

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
	"backupx/server/internal/repository"
)

func setWriteTargetEnabled(t *testing.T, repo repository.StorageTargetRepository, id uint, enabled bool) {
	t.Helper()
	ctx := context.Background()
	target, err := repo.FindByID(ctx, id)
	if err != nil || target == nil {
		t.Fatalf("lookup storage %d: %v", id, err)
	}
	target.Enabled = enabled
	if err := repo.Update(ctx, target); err != nil {
		t.Fatal(err)
	}
}

func TestDisabledStorageSkipsNewUploadsButKeepsExistingBackups(t *testing.T) {
	for _, mode := range []string{"full", model.BackupModeRepository} {
		t.Run(mode, func(t *testing.T) {
			s, paths := newDualTargetTask(t)
			ctx := context.Background()
			task, err := s.tasks.FindByID(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			task.BackupMode = mode
			if err := s.tasks.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			first, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || first.Status != "success" || first.StorageTargetID != 1 {
				t.Fatalf("first backup: %+v, %v", first, err)
			}
			setWriteTargetEnabled(t, s.targets, 1, false)

			second, err := s.RunTaskByIDSync(ctx, 1)
			if err != nil || second.Status != "success" || second.StorageTargetID != 2 {
				t.Fatalf("partial backup: %+v, %v", second, err)
			}
			if len(second.StorageUploadResults) != 2 || second.StorageUploadResults[0].Status != "failed" || !strings.Contains(second.StorageUploadResults[0].Error, "停用") {
				t.Fatalf("missing disabled result: %+v", second.StorageUploadResults)
			}
			if _, err := os.Stat(filepath.Join(paths[0], filepath.FromSlash(second.StoragePath))); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected file on disabled target: %v", err)
			}
			if _, err := os.Stat(filepath.Join(paths[1], filepath.FromSlash(second.StoragePath))); err != nil {
				t.Fatal(err)
			}
			download, err := s.DownloadRecord(ctx, first.ID)
			if err != nil {
				t.Fatal(err)
			}
			n, copyErr := io.Copy(io.Discard, download.Reader)
			if err := errors.Join(copyErr, download.Reader.Close()); err != nil || n == 0 {
				t.Fatalf("original download: %d bytes, %v", n, err)
			}
		})
	}
}
