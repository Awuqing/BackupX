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
// 「目标类型不符即拒绝」的原有语义。目录→文件的类型替换要求目录为空，或目录现有
// 内容全部在差异删除范围内（dirDeletions，相对 root 的本地路径集合）；替换前先
// 暂存完整文件，再在同目录改名备份旧目录并提交替换，准备或提交失败时旧目录及
// 子项原样保留。asides 收集因隐式父目录类型转换而暂存的旧文件/符号链接；为 nil 时
// 本次调用自行管理（失败回滚，成功清理）。
func restoreRegularFile(ctx context.Context, root *os.Root, name string, mode os.FileMode, modified time.Time, allowTypeChange bool, dirDeletions map[string]struct{}, asides *asideTracker, write func(io.Writer) error) (err error) {
	tracker := asides
	if tracker == nil {
		tracker = &asideTracker{}
		defer func() {
			if err != nil {
				err = errors.Join(err, rollbackAsides(root, *tracker))
			} else {
				discardAsides(root, *tracker)
			}
		}()
	}
	dir := filepath.Dir(name)
	if err := ensureRestoreParent(root, dir, 0o755, allowTypeChange, tracker); err != nil {
		return err
	}
	var replaceDir *dirSwapPlan
	if info, statErr := root.Lstat(name); statErr == nil {
		switch {
		case info.Mode().IsRegular():
		case info.IsDir():
			if !allowTypeChange {
				return fmt.Errorf("target is not a regular file: %s", name)
			}
			// 类型变化（目录→文件）：先校验旧目录内容全部可移除，再暂存临时文件。
			plan, planErr := newDirSwapPlan(root, name, info, dirDeletions)
			if planErr != nil {
				return planErr
			}
			replaceDir = plan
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
	// 提交前的最后检查：取消发生在暂存之后时仍不替换目标。
	if err := ctx.Err(); err != nil {
		return err
	}
	if replaceDir != nil {
		return replaceDir.swap(root, name, tmp)
	}
	return root.Rename(tmp, name)
}

// dirState 记录待替换目录的原状，用于替换失败时恢复。
type dirState struct {
	mode     os.FileMode
	modified time.Time
}

// pendingAside 记录为容纳新目录而被改名让位的旧文件/符号链接。
type pendingAside struct {
	path  string
	aside string
}

// asideTracker 收集未决的目录类型转换备份：整次恢复成功后清理，失败或取消时恢复原条目。
type asideTracker []pendingAside

// rollbackAsides 逆序撤销未决的目录类型转换：删除新建目录并恢复原文件/符号链接。
func rollbackAsides(root *os.Root, asides asideTracker) error {
	var err error
	for i := len(asides) - 1; i >= 0; i-- {
		a := asides[i]
		if rmErr := root.RemoveAll(a.path); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			err = errors.Join(err, rmErr)
			continue
		}
		if renameErr := root.Rename(a.aside, a.path); renameErr != nil {
			err = errors.Join(err, renameErr)
		}
	}
	return err
}

// discardAsides 在恢复成功后清理改名备份；清理尽力而为，失败不影响恢复结果。
func discardAsides(root *os.Root, asides asideTracker) {
	for _, a := range asides {
		_ = root.RemoveAll(a.aside)
	}
}

// ensureRestoreParent 逐级确保目录存在。allowTypeChange 为 false 时保留 MkdirAll 语义；
// 差异链中目录条目可能因 changedSince 省略，路径组件被旧文件/符号链接占据时
// 先改名让位再建目录；旧条目的清理延迟到整次恢复成功后（记录在 asides），
// 目录创建失败、子项恢复失败或取消时恢复原条目。
func ensureRestoreParent(root *os.Root, dir string, mode os.FileMode, allowTypeChange bool, asides *asideTracker) error {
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
		if err := ensureRestoreParent(root, filepath.Dir(dir), mode, true, asides); err != nil {
			return err
		}
		aside := filepath.Join(filepath.Dir(dir), ".backupx-aside-"+rand.Text())
		if err := root.Rename(dir, aside); err != nil {
			return err
		}
		if err := root.Mkdir(dir, mode); err != nil {
			return errors.Join(err, root.Rename(aside, dir))
		}
		if asides != nil {
			*asides = append(*asides, pendingAside{path: dir, aside: aside})
		} else {
			// 调用方未提供跟踪器时无法延迟提交，保持立即清理。
			_ = root.RemoveAll(aside)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := ensureRestoreParent(root, filepath.Dir(dir), mode, true, asides); err != nil {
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

// checkDirCovered 校验 dir 的现有条目全部位于 allowed（相对 root 的本地路径）中，
// 确保把目录替换为文件或符号链接前不会丢失未列入删除清单的内容。
func checkDirCovered(root *os.Root, dir string, allowed map[string]struct{}) error {
	f, err := root.Open(dir)
	if err != nil {
		return err
	}
	children, readErr := f.Readdirnames(-1)
	if err := errors.Join(readErr, f.Close()); err != nil {
		return err
	}
	for _, child := range children {
		childPath := filepath.Join(dir, child)
		if _, ok := allowed[childPath]; !ok {
			return fmt.Errorf("refuse to replace non-empty directory: %s", dir)
		}
		info, statErr := root.Lstat(childPath)
		if statErr != nil {
			return statErr
		}
		if info.IsDir() {
			if err := checkDirCovered(root, childPath, allowed); err != nil {
				return err
			}
		}
	}
	return nil
}

// dirSwapPlan 描述目录→文件/符号链接的类型替换。allowed 非空时仅允许旧目录中
// 列出的本地路径随替换一并移除（差异归档声明的删除）；为 nil 时只允许替换空目录。
type dirSwapPlan struct {
	state   dirState
	allowed map[string]struct{}
}

func newDirSwapPlan(root *os.Root, name string, info os.FileInfo, allowed map[string]struct{}) (*dirSwapPlan, error) {
	plan := &dirSwapPlan{state: dirState{mode: info.Mode(), modified: info.ModTime()}, allowed: allowed}
	if err := plan.check(root, name); err != nil {
		return nil, err
	}
	return plan, nil
}

func (p *dirSwapPlan) check(root *os.Root, name string) error {
	if p.allowed == nil {
		return checkEmptyDir(root, name)
	}
	return checkDirCovered(root, name, p.allowed)
}

// swap 在临时条目就绪后替换目录：复核现有内容仍在删除范围内，再把旧目录改名备份、
// 提交临时条目；提交失败时把旧目录改回原名。成功后才清理备份，因此准备或提交失败
// 都不会丢失原目录及子项。成功时 tmp 被消耗，失败时由调用方清理 tmp。
func (p *dirSwapPlan) swap(root *os.Root, name, tmp string) error {
	if err := p.check(root, name); err != nil {
		return err
	}
	aside := filepath.Join(filepath.Dir(name), ".backupx-old-"+rand.Text())
	if err := root.Rename(name, aside); err != nil {
		return err
	}
	if err := root.Rename(tmp, name); err != nil {
		if restoreErr := root.Rename(aside, name); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore original directory from %s: %w", aside, restoreErr))
		}
		return err
	}
	// 旧目录内容全部在删除范围内；替换成功后才清理，清理失败不影响恢复结果。
	_ = root.RemoveAll(aside)
	return nil
}

// swapDirForTemp 以目录交换方式替换空目录（保留原函数签名供调用与测试复用）。
func swapDirForTemp(root *os.Root, name, tmp string, st dirState) error {
	return (&dirSwapPlan{state: st}).swap(root, name, tmp)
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
