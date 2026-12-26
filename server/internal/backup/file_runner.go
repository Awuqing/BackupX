package backup

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

type FileRunner struct{}

func NewFileRunner() *FileRunner {
	return &FileRunner{}
}

func (r *FileRunner) Type() string {
	return "file"
}

func (r *FileRunner) Run(ctx context.Context, task TaskSpec, writer LogWriter) (result *RunResult, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 解析源路径列表：优先 SourcePaths，回退 SourcePath
	sourcePaths := task.SourcePaths
	if len(sourcePaths) == 0 && strings.TrimSpace(task.SourcePath) != "" {
		sourcePaths = []string{task.SourcePath}
	}
	if len(sourcePaths) == 0 {
		return nil, fmt.Errorf("source path is required")
	}

	// 验证所有路径存在
	for _, sp := range sourcePaths {
		cleaned := filepath.Clean(strings.TrimSpace(sp))
		if _, err := os.Stat(cleaned); err != nil {
			return nil, fmt.Errorf("stat source path %s: %w", cleaned, err)
		}
	}

	tempDir, artifactPath, err := createTempArtifact(task.TempDir, task.Name, "tar")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			result = nil
			err = errors.Join(err, os.RemoveAll(tempDir))
		}
	}()
	artifactFile, err := os.Create(artifactPath)
	if err != nil {
		return nil, fmt.Errorf("create tar artifact: %w", err)
	}
	tw := tar.NewWriter(artifactFile)
	defer func() { err = errors.Join(err, tw.Close(), artifactFile.Close()) }()

	excludes := normalizeExcludePatterns(task.ExcludePatterns)

	// 差异备份：基于上次全量清单仅打包新增/变更条目并记录删除；
	// 全量备份：记录完整清单（manifest）供后续差异比对。
	differential := task.Differential && len(task.BaseManifest.Entries) > 0
	baseIndex := map[string]ManifestEntry{}
	seen := map[string]struct{}{}
	var manifest *Manifest
	var delta *ManifestDelta
	if differential {
		delta = &ManifestDelta{Changed: make([]ManifestEntry, 0)}
		baseIndex = task.BaseManifest.index()
		writer.WriteLine(fmt.Sprintf("差异备份模式：基线含 %d 个条目", len(baseIndex)))
	} else {
		manifest = &Manifest{Entries: make([]ManifestEntry, 0)}
	}

	totalFileCount := 0
	totalDirCount := 0

	for i, sp := range sourcePaths {
		sourcePath := filepath.Clean(strings.TrimSpace(sp))
		info, err := os.Stat(sourcePath)
		if err != nil {
			return nil, fmt.Errorf("stat source path: %w", err)
		}

		baseParent := filepath.Dir(sourcePath)
		writer.WriteLine(fmt.Sprintf("开始打包源路径 [%d/%d]: %s", i+1, len(sourcePaths), sourcePath))
		fileCount := 0
		dirCount := 0

		walkErr := filepath.Walk(sourcePath, func(currentPath string, currentInfo os.FileInfo, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				return fmt.Errorf("read source entry %s: %w", currentPath, walkErr)
			}
			if currentInfo.IsDir() && filepath.Clean(currentPath) == filepath.Clean(tempDir) {
				return filepath.SkipDir
			}
			relPath, err := filepath.Rel(baseParent, currentPath)
			if err != nil {
				return err
			}
			archiveName := filepath.ToSlash(relPath)
			if shouldExcludeEntry(archiveName, currentInfo.IsDir(), excludes) {
				if currentInfo.IsDir() {
					writer.WriteLine(fmt.Sprintf("跳过排除目录 %s", archiveName))
					return filepath.SkipDir
				}
				return nil
			}
			if archiveName == deletionsEntryName {
				return fmt.Errorf("归档路径 %s 与差异备份元数据同名，请调整源目录或排除该路径", archiveName)
			}
			if currentPath == sourcePath && currentInfo.IsDir() {
				return nil
			}

			entry := entryFromInfo(archiveName, currentInfo)
			if differential {
				seen[entry.Path] = struct{}{}
				if !changedSince(baseIndex, entry) {
					return nil // 自全量以来未变更，跳过
				}
				delta.Changed = append(delta.Changed, entry)
			} else {
				manifest.Entries = append(manifest.Entries, entry)
			}

			if currentInfo.IsDir() {
				dirCount++
				writer.WriteLine(fmt.Sprintf("[DIR] 进入目录 %s", archiveName))
			}

			header, err := tar.FileInfoHeader(currentInfo, "")
			if err != nil {
				return err
			}
			header.Name = archiveName
			if err := tw.WriteHeader(header); err != nil {
				return err
			}

			if currentInfo.Mode().IsRegular() {
				// 每个文件在独立作用域内打开并关闭，避免在大目录树中累积打开的文件句柄。
				if copyErr := func() error {
					file, err := os.Open(currentPath)
					if err != nil {
						return err
					}
					_, copyErr := io.CopyN(tw, file, currentInfo.Size())
					return errors.Join(copyErr, file.Close())
				}(); copyErr != nil {
					return copyErr
				}
				fileCount++
				if fileCount%100 == 0 {
					writer.WriteLine(fmt.Sprintf("已打包 %d 个文件...", fileCount))
				}
			}
			return nil
		})
		if walkErr != nil {
			return nil, fmt.Errorf("walk source path %s: %w", sourcePath, walkErr)
		}
		if info.IsDir() {
			writer.WriteLine(fmt.Sprintf("源路径 [%d/%d] 打包完成（%d 个目录，%d 个文件）", i+1, len(sourcePaths), dirCount, fileCount))
		} else {
			writer.WriteLine(fmt.Sprintf("源路径 [%d/%d] 文件打包完成", i+1, len(sourcePaths)))
		}
		totalFileCount += fileCount
		totalDirCount += dirCount
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if differential {
		deletions := deletedPaths(baseIndex, seen)
		delta.Deleted = deletions
		if err := writeDeletionsEntry(tw, deletions); err != nil {
			return nil, err
		}
		writer.WriteLine(fmt.Sprintf("差异备份完成（%d 个目录、%d 个文件变更，删除 %d 项）", totalDirCount, totalFileCount, len(deletions)))
	} else if len(sourcePaths) > 1 {
		writer.WriteLine(fmt.Sprintf("全部源路径打包完成（共 %d 个目录，%d 个文件）", totalDirCount, totalFileCount))
	}
	return &RunResult{ArtifactPath: artifactPath, FileName: filepath.Base(artifactPath), TempDir: tempDir, Manifest: manifest, ManifestDelta: delta}, nil
}

func (r *FileRunner) Restore(ctx context.Context, task TaskSpec, artifactPath string, writer LogWriter) error {
	return r.RestoreFiles(ctx, task, []string{artifactPath}, writer)
}

// RestoreFiles 对已校验的全量和差异归档使用同一个目录句柄，整条恢复链只创建一次目标。
func (r *FileRunner) RestoreFiles(ctx context.Context, task TaskSpec, paths []string, writer LogWriter) (err error) {
	if len(paths) == 0 {
		return errors.New("empty file restore chain")
	}
	selected := newRestoreSelection(task.SelectedPaths)
	var root *os.Root
	for i, artifact := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		file, openErr := os.Open(artifact)
		if openErr != nil {
			return fmt.Errorf("open tar artifact: %w", openErr)
		}
		if root == nil {
			root, openErr = openFileRestoreRoot(task)
			if openErr != nil {
				return errors.Join(fmt.Errorf("open restore root: %w", openErr), file.Close())
			}
			defer func() { err = errors.Join(err, root.Close()) }()
		}
		if len(paths) > 1 {
			writer.WriteLine(fmt.Sprintf("恢复链 [%d/%d]：应用文件归档", i+1, len(paths)))
		}
		if err := errors.Join(restoreTar(ctx, root, selected, file, writer), file.Close()); err != nil {
			return err
		}
	}
	writer.WriteLine("文件恢复完成")
	return nil
}

func restoreTar(ctx context.Context, root *os.Root, selected restoreSelection, artifactFile *os.File, writer LogWriter) error {
	var pendingDeletions []string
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
		if !selected.includes(cleanName) {
			continue
		}
		targetPath, err := filepath.Localize(cleanName)
		if err != nil || !filepath.IsLocal(targetPath) {
			return fmt.Errorf("invalid restore path %q", cleanName)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(targetPath, os.FileMode(header.Mode).Perm()); err != nil {
				return fmt.Errorf("create restore dir: %w", err)
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := restoreRegularFile(ctx, root, targetPath, tr, os.FileMode(header.Mode).Perm()); err != nil {
				return fmt.Errorf("restore file %s: %w", cleanName, err)
			}
		}
	}
	// 选择性恢复时仅对选中范围应用删除，避免误删未选中的文件。
	if selected != nil {
		filtered := pendingDeletions[:0]
		for _, name := range pendingDeletions {
			if selected.includes(name) {
				filtered = append(filtered, name)
			}
		}
		pendingDeletions = filtered
	}
	return applyDeletions(ctx, root, pendingDeletions, writer)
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

// 先写同目录临时文件，读到截断归档、写入失败或取消时保留原文件。
func restoreRegularFile(ctx context.Context, root *os.Root, name string, src io.Reader, mode os.FileMode) (err error) {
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
	_, copyErr := io.Copy(file, src)
	if copyErr == nil {
		copyErr = file.Chmod(mode)
	}
	if err := errors.Join(copyErr, file.Close(), ctx.Err()); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// writeDeletionsEntry 将差异备份的删除路径列表写入归档特殊条目。
func writeDeletionsEntry(tw *tar.Writer, deletions []string) error {
	payload, err := json.Marshal(deletions)
	if err != nil {
		return fmt.Errorf("marshal deletions: %w", err)
	}
	header := &tar.Header{Name: deletionsEntryName, Mode: 0o600, Size: int64(len(payload)), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(header); err != nil {
		return fmt.Errorf("write deletions header: %w", err)
	}
	if _, err := tw.Write(payload); err != nil {
		return fmt.Errorf("write deletions body: %w", err)
	}
	return nil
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
		if errors.Is(err, os.ErrNotExist) {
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

func normalizeExcludePatterns(items []string) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			result = append(result, filepath.ToSlash(trimmed))
		}
	}
	return result
}

func shouldExcludeEntry(relPath string, isDir bool, patterns []string) bool {
	relPath = filepath.ToSlash(relPath)
	base := path.Base(relPath)
	for _, pattern := range patterns {
		if matched, _ := path.Match(pattern, relPath); matched {
			return true
		}
		if matched, _ := path.Match(pattern, base); matched {
			return true
		}
		if isDir && strings.TrimSuffix(pattern, "/") == base {
			return true
		}
	}
	return false
}
