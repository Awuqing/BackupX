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
	if err := ensureRestoreParent(root, dir, 0o755); err != nil {
		return err
	}
	if info, statErr := root.Lstat(name); statErr == nil {
		switch {
		case info.Mode().IsRegular():
		case info.IsDir():
			// 类型变化（目录→文件）：仅替换空目录；含其他文件的目录原样保留并报错。
			if err := removeEmptyRestoreDir(root, name); err != nil {
				return err
			}
		case info.Mode()&os.ModeSymlink != 0:
			// 类型变化（符号链接→文件）：临时文件改名时直接替换旧链接。
		default:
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

// ensureRestoreParent 逐级确保目录存在。差异链中目录条目可能因 changedSince 省略，
// 路径组件被旧文件/符号链接占据时按归档意图替换为目录，由子项隐式重建。
func ensureRestoreParent(root *os.Root, dir string, mode os.FileMode) error {
	if dir == "." || dir == "" || dir == string(filepath.Separator) {
		return nil
	}
	info, err := root.Lstat(dir)
	if err == nil {
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf("restore parent is not a directory: %s", dir)
		}
		if err := root.Remove(dir); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := ensureRestoreParent(root, filepath.Dir(dir), mode); err != nil {
		return err
	}
	if err := root.Mkdir(dir, mode); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

// removeEmptyRestoreDir 仅移除空目录以支持类型变化；含其他内容的目录原样保留。
func removeEmptyRestoreDir(root *os.Root, name string) error {
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	children, readErr := f.Readdirnames(1)
	if errors.Is(readErr, io.EOF) {
		readErr = nil
	}
	if err := errors.Join(readErr, f.Close()); err != nil {
		return err
	}
	if len(children) > 0 {
		return fmt.Errorf("refuse to replace non-empty directory: %s", name)
	}
	return root.Remove(name)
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
