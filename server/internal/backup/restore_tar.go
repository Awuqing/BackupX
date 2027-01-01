package backup

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
)

func (r *FileRunner) Restore(ctx context.Context, task TaskSpec, artifactPath string, writer LogWriter) error {
	return r.RestoreFiles(ctx, task, []string{artifactPath}, writer)
}

// RestoreFiles 对已校验的全量和差异归档使用同一个目录句柄，整条恢复链只创建一次目标。
func (r *FileRunner) RestoreFiles(ctx context.Context, task TaskSpec, paths []string, writer LogWriter) (err error) {
	if len(paths) == 0 {
		return errors.New("empty file restore chain")
	}
	state := tarRestore{
		selected:    newRestoreSelection(task.SelectedPaths),
		fresh:       task.NewDirectoryOnly,
		links:       make(map[string]pendingArchiveLink),
		directories: make(map[string]directoryMetadata),
	}
	if state.fresh && len(paths) > 1 {
		state.newer = make(map[string]struct{})
	}
	// 类型转换产生的旧条目备份延迟到整次恢复成功后清理；失败或取消时恢复原条目。
	defer func() {
		if state.root == nil {
			return
		}
		if err != nil {
			err = errors.Join(err, rollbackAsides(state.root, state.asides))
		} else {
			discardAsides(state.root, state.asides)
		}
		err = errors.Join(err, state.root.Close())
	}()
	for step := range paths {
		index := step
		// 仅在独占新目录时先写差异版，随后从全量归档补齐未变更的路径。
		// 不把已删除、已替换的旧内容写入新目录，也无需删除任何落地文件。
		if state.fresh {
			index = len(paths) - 1 - step
		}
		artifact := paths[index]
		if err := ctx.Err(); err != nil {
			return err
		}
		file, openErr := os.Open(artifact)
		if openErr != nil {
			return fmt.Errorf("open tar artifact: %w", openErr)
		}
		if state.root == nil {
			state.root, openErr = openFileRestoreRoot(task)
			if openErr != nil {
				return errors.Join(fmt.Errorf("open restore root: %w", openErr), file.Close())
			}
		}
		if len(paths) > 1 {
			writer.WriteLine(fmt.Sprintf("恢复链 [%d/%d]：应用第 %d 份归档", step+1, len(paths), index+1))
		}
		if err := errors.Join(state.extract(ctx, file, index > 0, writer), file.Close()); err != nil {
			return err
		}
	}
	// 常规内容落地之后再写链接，避免解包同一归档的后续条目时经过新链接。
	// 每个链接只按它自身来源（差异归档或全量归档）决定是否允许类型替换。
	for name, link := range state.links {
		if err := ctx.Err(); err != nil {
			return err
		}
		replacedDir := false
		if local, localErr := filepath.Localize(name); localErr == nil {
			if info, statErr := state.root.Lstat(local); statErr == nil && info.IsDir() {
				replacedDir = true
			}
		}
		if err := restoreArchiveLink(state.root, name, link.target, link.allowTypeChange, link.deletions, &state.asides); err != nil {
			return fmt.Errorf("restore symlink %q: %w", name, err)
		}
		if replacedDir {
			// 链接已成功替换旧目录：被移除子树的目录元数据与待落地链接不再有效。
			state.dropReplacedSubtree(name)
		}
		if len(link.reserved) > 0 {
			writer.WriteLine(fmt.Sprintf("已应用差异删除 %d 项", len(link.reserved)))
		}
	}
	if state.fresh {
		if err := verifyRestoredSelection(ctx, state.root, task.SelectedPaths); err != nil {
			return err
		}
	}
	if err := restoreDirectoryMetadata(ctx, state.root, slices.Collect(maps.Values(state.directories))); err != nil {
		return err
	}
	writer.WriteLine("文件恢复完成")
	return nil
}

type tarRestore struct {
	links       map[string]pendingArchiveLink
	root        *os.Root
	selected    restoreSelection
	fresh       bool
	newer       map[string]struct{}
	directories map[string]directoryMetadata
	asides      asideTracker
}

// pendingArchiveLink 是等待统一落地的符号链接。allowTypeChange 记录该链接是否
// 来自合并模式的差异归档；reserved 是为替换旧目录而预留的差异删除条目（归档名），
// deletions 是对应的本地路径集合（nil 表示只允许替换空目录）。
type pendingArchiveLink struct {
	target          string
	allowTypeChange bool
	reserved        []string
	deletions       map[string]struct{}
}

func (s *tarRestore) extract(ctx context.Context, artifactFile *os.File, delta bool, writer LogWriter) error {
	var pendingDeletions []string
	// 仅合并模式的差异归档允许类型替换；全量与 CDC 保留原有拒绝语义。
	allowTypeChange := delta && !s.fresh
	// 预读删除清单但不提前应用：仅当类型碰撞需要清理旧子项时按需应用
	// 必要子集，其余仍延迟到提取成功后，保留原有失败保护。
	scanned := false
	if allowTypeChange {
		deletions, scanErr := scanTarDeletions(artifactFile)
		if scanErr != nil {
			return scanErr
		}
		pendingDeletions = s.filterDeletions(deletions)
		scanned = true
		if _, err := artifactFile.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("rewind tar artifact: %w", err)
		}
	}
	tr := tar.NewReader(artifactFile)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}
		// 差异归档的删除清单不落地，留待提取完成后统一应用（避免被同批新增条目误删）。
		if header.Name == deletionsEntryName {
			if scanned {
				continue
			}
			data, readErr := io.ReadAll(tr)
			if readErr != nil {
				return fmt.Errorf("read deletions entry: %w", readErr)
			}
			if jsonErr := json.Unmarshal(data, &pendingDeletions); jsonErr != nil {
				return fmt.Errorf("parse deletions entry: %w", jsonErr)
			}
			continue
		}
		cleanName := strings.TrimSuffix(header.Name, "/")
		if cleanName == "." || cleanName == "" {
			continue
		}
		// 选择性恢复：仅提取被选中的文件/目录（及其子项）。
		if !s.selected.includes(cleanName) {
			continue
		}
		if _, replaced := s.newer[cleanName]; replaced {
			continue
		}
		if s.fresh && delta {
			s.newer[cleanName] = struct{}{}
		}
		targetPath, err := filepath.Localize(cleanName)
		if err != nil || !filepath.IsLocal(targetPath) {
			return fmt.Errorf("invalid restore path %q", cleanName)
		}
		// 链接最后统一落地。后续归档的同名条目应覆盖之前暂存的链接；
		// 被覆盖链接预留的删除条目交回本步骤，按正常流程重新判定。
		if prior, ok := s.links[cleanName]; ok {
			delete(s.links, cleanName)
			pendingDeletions = append(pendingDeletions, prior.reserved...)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			// 合并到已有目录时不改变用户原有目录的权限和时间。对新建目录
			// 等所有子项和差异归档写入后再恢复权限，以支持只读源目录。
			if _, created := s.directories[cleanName]; !s.fresh && !created {
				info, err := s.root.Lstat(targetPath)
				if err == nil {
					if info.IsDir() {
						continue
					}
					if !allowTypeChange || (!info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0) {
						return fmt.Errorf("restore target is not a directory: %s", cleanName)
					}
					// 类型变化（文件/符号链接→目录）：ensureRestoreParent 改名让位
					// 并建目录；旧条目的清理延迟到整次恢复成功后，失败/取消时恢复。
				}
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			if err := ensureRestoreParent(s.root, targetPath, 0o700, allowTypeChange, &s.asides); err != nil {
				return fmt.Errorf("create restore dir: %w", err)
			}
			s.directories[cleanName] = directoryMetadata{path: targetPath, mode: os.FileMode(header.Mode), modified: header.ModTime}
		case tar.TypeSymlink:
			if header.Linkname == "" {
				writer.WriteLine(fmt.Sprintf("跳过旧归档中未记录目标的符号链接 %s", cleanName))
				continue
			}
			if _, err := archiveLinkTarget(cleanName, header.Linkname); err != nil {
				return err
			}
			delete(s.directories, cleanName)
			link := pendingArchiveLink{target: header.Linkname, allowTypeChange: allowTypeChange}
			if allowTypeChange && scanned && len(pendingDeletions) > 0 {
				if info, statErr := s.root.Lstat(targetPath); statErr == nil && info.IsDir() {
					// 链接替换旧目录：预留该路径下的删除条目，待链接落地时校验覆盖并整体交换。
					link.reserved, link.deletions = pendingDeletionsUnder(cleanName, pendingDeletions)
					pendingDeletions = withoutNames(pendingDeletions, link.reserved)
				}
			}
			s.links[cleanName] = link
		case tar.TypeReg, tar.TypeRegA:
			delete(s.directories, cleanName)
			var dirDeletions map[string]struct{}
			var consumed []string
			replacedDir := false
			if allowTypeChange && scanned {
				if info, statErr := s.root.Lstat(targetPath); statErr == nil && info.IsDir() {
					// 文件替换旧目录：只有该路径下的删除条目覆盖旧目录全部子项时才允许。
					replacedDir = true
					consumed, dirDeletions = pendingDeletionsUnder(cleanName, pendingDeletions)
				}
			}
			err := restoreRegularFile(ctx, s.root, targetPath, os.FileMode(header.Mode).Perm(), header.ModTime, allowTypeChange, dirDeletions, &s.asides, func(dst io.Writer) error {
				_, copyErr := io.Copy(dst, tr)
				return copyErr
			})
			if err != nil {
				return fmt.Errorf("restore file %s: %w", cleanName, err)
			}
			pendingDeletions = withoutNames(pendingDeletions, consumed)
			if replacedDir {
				// 替换已提交：被移除子树的目录元数据与等待落地的链接不再有效。
				s.dropReplacedSubtree(cleanName)
			}
			if len(consumed) > 0 {
				writer.WriteLine(fmt.Sprintf("已应用差异删除 %d 项", len(consumed)))
			}
		}
	}
	if s.fresh {
		for _, name := range pendingDeletions {
			if !ValidArchivePath(name) {
				return fmt.Errorf("invalid deletion path %q", name)
			}
			// 每个消失的目录和子项均有独立的删除记录，按完整归档名精确匹配。
			if delta && s.selected.includes(name) {
				s.newer[name] = struct{}{}
			}
		}
		return nil
	}
	// 选择性恢复时仅对选中范围应用删除，避免误删未选中的文件。
	pendingDeletions = s.filterDeletions(pendingDeletions)
	var released []string
	for _, name := range pendingDeletions {
		if link, ok := s.links[name]; ok {
			delete(s.links, name)
			released = append(released, link.reserved...)
		}
		delete(s.directories, name)
	}
	pendingDeletions = append(pendingDeletions, released...)
	return applyDeletions(ctx, s.root, pendingDeletions, writer)
}

// filterDeletions 选择性恢复时仅保留选中范围内的删除，避免误删未选中的文件。
func (s *tarRestore) filterDeletions(deletions []string) []string {
	if s.selected == nil {
		return deletions
	}
	filtered := deletions[:0]
	for _, name := range deletions {
		if s.selected.includes(name) {
			filtered = append(filtered, name)
		}
	}
	return filtered
}

// pendingDeletionsUnder 取出待删除清单中严格位于 cleanName 之下的归档名，
// 并转换成本地路径集合。这些删除不提前执行：目录→文件/符号链接的类型替换
// 只有在该清单覆盖旧目录全部现有子项时才整体交换，失败或取消时原目录保持不动。
func pendingDeletionsUnder(cleanName string, pending []string) ([]string, map[string]struct{}) {
	prefix := cleanName + "/"
	var names []string
	var allowed map[string]struct{}
	for _, name := range pending {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		local, err := filepath.Localize(name)
		if err != nil || !filepath.IsLocal(local) || local == "." {
			continue
		}
		if allowed == nil {
			allowed = make(map[string]struct{})
		}
		allowed[local] = struct{}{}
		names = append(names, name)
	}
	return names, allowed
}

// withoutNames 从待删除清单中移除已随类型替换处理的归档名。
func withoutNames(pending, remove []string) []string {
	if len(remove) == 0 {
		return pending
	}
	drop := make(map[string]struct{}, len(remove))
	for _, name := range remove {
		drop[name] = struct{}{}
	}
	kept := pending[:0]
	for _, name := range pending {
		if _, ok := drop[name]; !ok {
			kept = append(kept, name)
		}
	}
	return kept
}

// dropReplacedSubtree 在目录被文件或符号链接成功替换后，移除该子树中已失效的
// 目录元数据与等待落地的暂存链接。只在替换成功提交之后调用，失败前不得清理旧状态。
func (s *tarRestore) dropReplacedSubtree(cleanName string) {
	prefix := cleanName + "/"
	for name := range s.directories {
		if strings.HasPrefix(name, prefix) {
			delete(s.directories, name)
		}
	}
	for name := range s.links {
		if strings.HasPrefix(name, prefix) {
			delete(s.links, name)
		}
	}
}

// scanTarDeletions 预读差异归档的删除清单。清单约定写在归档末尾；本地可寻址
// 文件快速跳过条目内容，读取后由调用方回卷再正式提取。无清单时返回 nil。
func scanTarDeletions(artifactFile *os.File) ([]string, error) {
	if _, err := artifactFile.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek tar artifact: %w", err)
	}
	tr := tar.NewReader(artifactFile)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("scan tar entry: %w", err)
		}
		if header.Name == deletionsEntryName {
			data, readErr := io.ReadAll(tr)
			if readErr != nil {
				return nil, fmt.Errorf("read deletions entry: %w", readErr)
			}
			var deletions []string
			if jsonErr := json.Unmarshal(data, &deletions); jsonErr != nil {
				return nil, fmt.Errorf("parse deletions entry: %w", jsonErr)
			}
			return deletions, nil
		}
	}
}

// 只移除差异清单中明确列出的条目。子项先于父目录，保留目标目录中额外的文件。
func applyDeletions(ctx context.Context, root *os.Root, deletions []string, writer LogWriter) error {
	sort.Sort(sort.Reverse(sort.StringSlice(deletions)))
	removed := 0
	for _, name := range deletions {
		if err := ctx.Err(); err != nil {
			return err
		}
		local, err := filepath.Localize(name)
		if err != nil || !filepath.IsLocal(local) || local == "." {
			return fmt.Errorf("invalid deletion path %q", name)
		}
		info, err := root.Lstat(local)
		// 路径组件已被差异链改为文件时（Linux 报 ENOTDIR），该删除目标必然不存在。
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return err
		}
		if info.IsDir() {
			f, openErr := root.Open(local)
			if openErr != nil {
				return openErr
			}
			children, readErr := f.Readdirnames(1)
			if errors.Is(readErr, io.EOF) {
				readErr = nil
			}
			if err := errors.Join(readErr, f.Close()); err != nil {
				return err
			}
			if len(children) > 0 {
				writer.WriteLine(fmt.Sprintf("保留含其他文件的目录：%s", name))
				continue
			}
		}
		if err := root.Remove(local); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("apply deletion %s: %w", name, err)
		}
		removed++
	}
	if removed > 0 {
		writer.WriteLine(fmt.Sprintf("已应用差异删除 %d 项", removed))
	}
	return nil
}
