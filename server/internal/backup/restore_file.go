package backup

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// 先写同目录临时文件。数据、权限和时间戳全部写入后再替换，失败或取消时保留原文件。
func restoreRegularFile(ctx context.Context, root *os.Root, name string, mode os.FileMode, modified time.Time, write func(io.Writer) error) (err error) {
	dir := filepath.Dir(name)
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if info, statErr := root.Lstat(name); statErr == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("target is not a regular file: %s", name)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	tmp := filepath.Join(dir, ".backupx-restore-"+rand.Text())
	file, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, root.Remove(tmp))
		}
	}()
	writeErr := write(file)
	if writeErr == nil {
		writeErr = file.Chmod(mode.Perm())
	}
	if err := errors.Join(writeErr, file.Close(), ctx.Err()); err != nil {
		return err
	}
	if !modified.IsZero() {
		if err := root.Chtimes(tmp, modified, modified); err != nil {
			return fmt.Errorf("restore timestamp: %w", err)
		}
	}
	return root.Rename(tmp, name)
}

// restoreSelection 在一次恢复中只构建一次索引。逐级查找父目录，成本随路径深度变化，
// 无需为每个归档条目遍历全部选项。仅 nil 表示恢复整个归档。
type restoreSelection map[string]struct{}

func newRestoreSelection(paths []string) restoreSelection {
	if len(paths) == 0 {
		return nil
	}
	selected := make(restoreSelection, len(paths))
	for _, name := range paths {
		if ValidArchivePath(name) {
			selected[name] = struct{}{}
		}
	}
	return selected
}

func (s restoreSelection) includes(name string) bool {
	if s == nil {
		return true
	}
	for ; name != ""; name = archiveParent(name) {
		if _, ok := s[name]; ok {
			return true
		}
	}
	return false
}

// 新目录初始为空。检查每个显式选项的实际落点，避免旧清单中的缺失条目被静默报为成功。
// 在收紧目录权限前检查，目录可为归档中由文件隐含的父目录。
func verifyRestoredSelection(ctx context.Context, root *os.Root, paths []string) error {
	for _, name := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		local, err := filepath.Localize(name)
		if err != nil || !ValidArchivePath(name) || !filepath.IsLocal(local) {
			return fmt.Errorf("invalid selected path %q", name)
		}
		if _, err := root.Lstat(local); err != nil {
			return fmt.Errorf("无法确认所选路径已恢复 %q: %w", name, err)
		}
	}
	return ctx.Err()
}
