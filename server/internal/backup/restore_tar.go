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
		links:       make(map[string]string),
		directories: make(map[string]directoryMetadata),
	}
	if state.fresh && len(paths) > 1 {
		state.newer = make(map[string]struct{})
	}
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
			defer func() { err = errors.Join(err, state.root.Close()) }()
		}
		if len(paths) > 1 {
			writer.WriteLine(fmt.Sprintf("恢复链 [%d/%d]：应用第 %d 份归档", step+1, len(paths), index+1))
		}
		if err := errors.Join(state.extract(ctx, file, index > 0, writer), file.Close()); err != nil {
			return err
		}
	}
	// 常规内容落地之后再写链接，避免解包同一归档的后续条目时经过新链接。
	for name, target := range state.links {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := restoreArchiveLink(state.root, name, target, state.sawDelta); err != nil {
			return fmt.Errorf("restore symlink %q: %w", name, err)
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
	links       map[string]string
	root        *os.Root
	selected    restoreSelection
	fresh       bool
	newer       map[string]struct{}
	directories map[string]directoryMetadata
	sawDelta    bool
}

func (s *tarRestore) extract(ctx context.Context, artifactFile *os.File, delta bool, writer LogWriter) error {
	var pendingDeletions []string
	// 仅合并模式的差异归档允许类型替换；全量与 CDC 保留原有拒绝语义。
	allowTypeChange := delta && !s.fresh
	if allowTypeChange {
		s.sawDelta = true
	}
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
		// 链接最后统一落地。后续归档的同名条目应覆盖之前暂存的链接。
		delete(s.links, cleanName)
		// 类型碰撞：按需应用清单中该路径下的删除子集以清理旧子项；
		// 其余删除仍延迟到提取成功后应用。
		if scanned && len(pendingDeletions) > 0 && typeConflictAt(s.root, targetPath, header.Typeflag) {
			rest, err := s.applyDeletionsUnder(ctx, cleanName, pendingDeletions, writer)
			if err != nil {
				return err
			}
			pendingDeletions = rest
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
					// 并建目录，建目录失败时恢复原条目。
				}
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			if err := ensureRestoreParent(s.root, targetPath, 0o700, allowTypeChange); err != nil {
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
			s.links[cleanName] = header.Linkname
		case tar.TypeReg, tar.TypeRegA:
			delete(s.directories, cleanName)
			err := restoreRegularFile(ctx, s.root, targetPath, os.FileMode(header.Mode).Perm(), header.ModTime, allowTypeChange, func(dst io.Writer) error {
				_, copyErr := io.Copy(dst, tr)
				return copyErr
			})
			if err != nil {
				return fmt.Errorf("restore file %s: %w", cleanName, err)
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
	for _, name := range pendingDeletions {
		delete(s.links, name)
		delete(s.directories, name)
	}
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

// typeConflictAt 判断既有目标类型与归档条目类型是否不一致。
func typeConflictAt(root *os.Root, targetPath string, flag byte) bool {
	info, err := root.Lstat(targetPath)
	if err != nil {
		return false
	}
	switch flag {
	case tar.TypeDir:
		return !info.IsDir()
	case tar.TypeSymlink:
		return info.IsDir()
	case tar.TypeReg, tar.TypeRegA:
		return !info.Mode().IsRegular()
	}
	return false
}

// applyDeletionsUnder 应用并移除清单中 cleanName 的严格后代删除，返回剩余清单。
// 仅类型碰撞时调用；应用的子集是归档声明删除的旧子项，失败后重跑恢复可收敛。
func (s *tarRestore) applyDeletionsUnder(ctx context.Context, cleanName string, pending []string, writer LogWriter) ([]string, error) {
	prefix := cleanName + "/"
	var under, rest []string
	for _, name := range pending {
		if strings.HasPrefix(name, prefix) {
			under = append(under, name)
		} else {
			rest = append(rest, name)
		}
	}
	if len(under) == 0 {
		return pending, nil
	}
	for _, name := range under {
		delete(s.links, name)
		delete(s.directories, name)
	}
	if err := applyDeletions(ctx, s.root, under, writer); err != nil {
		return pending, err
	}
	return rest, nil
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
