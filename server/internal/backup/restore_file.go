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
// allowTypeChange 仅由差异链恢复传入；其他调用方（全量、CDC 仓库）保留
// 「目标类型不符即拒绝」的原有语义。类型替换延后到临时文件完全就绪之后，
// 替换失败时恢复原目录。
func restoreRegularFile(ctx context.Context, root *os.Root, name string, mode os.FileMode, modified time.Time, allowTypeChange bool, write func(io.Writer) error) (err error) {
	dir := filepath.Dir(name)
	if err := ensureRestoreParent(root, dir, 0o755, allowTypeChange); err != nil {
		return err
	}
	var replaceDir *dirState
	if info, statErr := root.Lstat(name); statErr == nil {
		switch {
		case info.Mode().IsRegular():
		case info.IsDir():
			if !allowTypeChange {
				return fmt.Errorf("target is not a regular file: %s", name)
			}
			// 类型变化（目录→文件）：仅替换空目录；先记录原状，替换延后到临时文件就绪。
			if err := checkEmptyDir(root, name); err != nil {
				return err
			}
			replaceDir = &dirState{mode: info.Mode(), modified: info.ModTime()}
		case info.Mode()&os.ModeSymlink != 0:
			if !allowTypeChange {
				return fmt.Errorf("target is not a regular file: %s", name)
			}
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
	if replaceDir != nil {
		return swapDirForTemp(root, name, tmp, *replaceDir)
	}
	return root.Rename(tmp, name)
}

// dirState 记录待替换目录的原状，用于替换失败时恢复。
type dirState struct {
	mode     os.FileMode
	modified time.Time
}

// ensureRestoreParent 逐级确保目录存在。allowTypeChange 为 false 时保留 MkdirAll 语义；
// 差异链中目录条目可能因 changedSince 省略，路径组件被旧文件/符号链接占据时
// 先改名让位再建目录，建目录失败时恢复原条目，由子项隐式重建。
func ensureRestoreParent(root *os.Root, dir string, mode os.FileMode, allowTypeChange bool) error {
	if !allowTypeChange {
		return root.MkdirAll(dir, mode)
	}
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
		if err := ensureRestoreParent(root, filepath.Dir(dir), mode, true); err != nil {
			return err
		}
		aside := filepath.Join(filepath.Dir(dir), ".backupx-aside-"+rand.Text())
		if err := root.Rename(dir, aside); err != nil {
			return err
		}
		if err := root.Mkdir(dir, mode); err != nil {
			return errors.Join(err, root.Rename(aside, dir))
		}
		// 旧条目已被目录取代；清理尽力而为，失败不影响恢复结果。
		_ = root.Remove(aside)
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := ensureRestoreParent(root, filepath.Dir(dir), mode, true); err != nil {
		return err
	}
	if err := root.Mkdir(dir, mode); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

// checkEmptyDir 校验目录为空；含其他内容的目录原样保留。
func checkEmptyDir(root *os.Root, name string) error {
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
	return nil
}

// swapDirForTemp 在临时条目就绪后替换空目录：复核仍为空→移除→改名；
// 改名失败时按原状恢复目录。成功时 tmp 被消耗，失败时由调用方清理 tmp。
func swapDirForTemp(root *os.Root, name, tmp string, st dirState) error {
	if err := checkEmptyDir(root, name); err != nil {
		return err
	}
	if err := root.Remove(name); err != nil {
		return err
	}
	if err := root.Rename(tmp, name); err != nil {
		if mkErr := root.Mkdir(name, st.mode.Perm()); mkErr != nil {
			return errors.Join(err, fmt.Errorf("restore original directory: %w", mkErr))
		}
		if !st.modified.IsZero() {
			_ = root.Chtimes(name, st.modified, st.modified)
		}
		return err
	}
	return nil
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
