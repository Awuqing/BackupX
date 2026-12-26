package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"backupx/server/internal/backup"
	"backupx/server/internal/model"
)

// verifyFiles 只传入新建的演练目录。即使用户修改了任务源路径，演练也不会写入该位置。
func (s *VerificationService) verifyFiles(ctx context.Context, record *model.BackupRecord, sandbox string, logger *backup.ExecutionLogger) (string, error) {
	chain, err := loadBackupChain(ctx, s.records, record)
	if err != nil {
		return "", err
	}
	destination, err := filepath.Abs(filepath.Join(sandbox, "restored"))
	if err != nil {
		return "", err
	}
	spec := backup.TaskSpec{Type: model.BackupTaskTypeFile, RestoreTargetPath: destination, NewDirectoryOnly: true}
	logger.Infof("在独立临时目录演练文件恢复（恢复链含 %d 个备份）", len(chain))
	artifacts := make([]string, 0, len(chain))
	for i := range chain {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		source := &chain[i]
		if err := s.validateClusterAccessible(ctx, source); err != nil {
			return "", err
		}
		provider, err := resolveStorageProvider(ctx, s.targets, s.storageRegistry, s.cipher, source.StorageTargetID)
		if err != nil {
			return "", err
		}
		logger.Infof("演练进度 [%d/%d]：备份 #%d", i+1, len(chain), source.ID)
		if source.BackupKind == model.BackupKindRepository {
			store := backup.NewRepositoryStore(s.cipher.Key())
			err := store.Restore(ctx, provider, source.StoragePath, source.Checksum, spec, logger)
			closeExecutionStorage(ctx, provider, logger)
			if err != nil {
				return "", err
			}
			continue
		}
		artifact, err := downloadPreparedArtifact(ctx, provider, s.cipher, source, sandbox, logger)
		closeExecutionStorage(ctx, provider, logger)
		if err != nil {
			return "", fmt.Errorf("备份 #%d 预检失败：%w", source.ID, err)
		}
		artifacts = append(artifacts, artifact)
	}
	if len(artifacts) > 0 {
		// 与文件恢复页共用新目录模式，验证全部归档后再一次性应用恢复链。
		if err := backup.NewFileRunner().RestoreFiles(ctx, spec, artifacts, logger); err != nil {
			return "", fmt.Errorf("隔离恢复文件失败：%w", err)
		}
	}
	if strings.TrimSpace(chain[0].Manifest) == "" || (len(chain) > 1 && strings.TrimSpace(record.Manifest) == "") {
		return fmt.Sprintf("已在隔离目录恢复 %d 个备份，旧记录缺少完整清单，未比对条目", len(chain)), nil
	}
	manifest, _, err := contentManifest(chain)
	if err != nil {
		return "", err
	}
	if err := compareRestoredFiles(ctx, destination, manifest); err != nil {
		return "", err
	}
	return fmt.Sprintf("隔离恢复通过（%d 个备份，已核对 %d 个条目）", len(chain), len(manifest.Entries)), nil
}

// 按实际目录遍历核对路径、类型、链接目标和文件大小，避免将清单路径直接用作磁盘访问路径。
func compareRestoredFiles(ctx context.Context, dir string, manifest backup.Manifest) error {
	expected := make(map[string]backup.ManifestEntry, len(manifest.Entries))
	for _, entry := range manifest.Entries {
		if _, exists := expected[entry.Path]; exists {
			return fmt.Errorf("归档路径重复：%s", entry.Path)
		}
		expected[entry.Path] = entry
	}
	restored := os.DirFS(dir)
	err := fs.WalkDir(restored, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		item, ok := expected[name]
		// 归档可省略父目录条目，恢复时会自动创建。
		if !ok && entry.IsDir() {
			return nil
		}
		if !ok || item.IsDir != entry.IsDir() {
			return fmt.Errorf("恢复内容与清单不一致：%s", name)
		}
		if item.LinkTarget != "" {
			if entry.Type()&os.ModeSymlink == 0 {
				return fmt.Errorf("恢复条目不是清单中的符号链接：%s", name)
			}
			target, err := fs.ReadLink(restored, name)
			if err != nil {
				return err
			}
			if !item.MatchesLinkTarget(target) {
				return fmt.Errorf("恢复链接目标与清单不一致：%s", name)
			}
		} else if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if info.Size() != item.Size {
				return fmt.Errorf("恢复文件大小与清单不一致：%s", name)
			}
		}
		delete(expected, name)
		return nil
	})
	if err != nil {
		return err
	}
	if len(expected) != 0 {
		return fmt.Errorf("恢复目录中缺少 %d 个清单条目", len(expected))
	}
	return nil
}

// 演练恢复的目录可能只读，第一次清理失败后仅处理本次沙箱中残留的目录。
// WalkDir 先访问父目录且不跟随符号链接。源目录和正式恢复目录不进入此流程。
func removeVerificationSandbox(sandbox string) error {
	err := os.RemoveAll(sandbox)
	if err == nil || !errors.Is(err, os.ErrPermission) {
		return err
	}
	root, openErr := os.OpenRoot(sandbox)
	if openErr != nil {
		return errors.Join(err, openErr)
	}
	walkErr := fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		return root.Chmod(filepath.FromSlash(name), 0o700)
	})
	if cleanupErr := errors.Join(walkErr, root.Close()); cleanupErr != nil {
		return errors.Join(err, cleanupErr)
	}
	return os.RemoveAll(sandbox)
}
