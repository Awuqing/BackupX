package backup

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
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

	// 预先识别同名源目录。多个来源合并时没有唯一的目录权限和时间戳。
	rootCount := make(map[string]int, len(sourcePaths))
	hasDotRoot := false
	for _, sp := range sourcePaths {
		cleaned := filepath.Clean(strings.TrimSpace(sp))
		rootCount[filepath.Base(cleaned)]++
		if cleaned == filepath.Dir(cleaned) {
			hasDotRoot = true
		}
		if _, err := os.Lstat(cleaned); err != nil {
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
	tempInfo, err := os.Stat(tempDir)
	if err != nil {
		return nil, fmt.Errorf("stat temporary directory: %w", err)
	}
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
	// 旧基线可能包含现在应跳过的目录。沿用它会把排除项写进删除清单，
	// 合并恢复时可能误删目标目录中的文件。
	if differential && len(excludes) > 0 && baselineHasExcludedDirectory(task.BaseManifest, excludes, rootCount, hasDotRoot) {
		writer.WriteLine("全量基线包含当前排除的目录，本次重新建立全量基线")
		differential = false
	}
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

	roots := make(map[string]bool, len(sourcePaths))
	totalFileCount := 0
	totalDirCount := 0

	for i, sp := range sourcePaths {
		sourcePath := filepath.Clean(strings.TrimSpace(sp))
		info, err := os.Lstat(sourcePath)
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
			if currentInfo.IsDir() && os.SameFile(currentInfo, tempInfo) {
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
			if currentPath == sourcePath {
				// 同名源目录允许合并不同子项，但不能同时作为源文件。
				if isDir, exists := roots[archiveName]; exists && (!isDir || !currentInfo.IsDir()) {
					return fmt.Errorf("多个备份源指向同一归档路径 %q，请拆分任务或更改源路径", archiveName)
				}
				roots[archiveName] = currentInfo.IsDir()
				if currentInfo.IsDir() && (archiveName == "." || rootCount[archiveName] > 1) {
					return nil
				}
			}
			entry := entryFromInfo(archiveName, currentInfo)
			switch {
			case currentInfo.Mode()&os.ModeSymlink != 0:
				link, err := os.Readlink(currentPath)
				if err != nil {
					return fmt.Errorf("read symlink %q: %w", archiveName, err)
				}
				if _, err := archiveLinkTarget(archiveName, link); err != nil {
					if currentPath == sourcePath {
						return err
					}
					writer.WriteLine(fmt.Sprintf("跳过目标不在归档内的符号链接 %s", archiveName))
					return nil
				}
				entry.LinkTarget = link
			case !currentInfo.IsDir() && !currentInfo.Mode().IsRegular():
				if currentPath == sourcePath {
					return fmt.Errorf("unsupported file type: %s", archiveName)
				}
				writer.WriteLine(fmt.Sprintf("跳过不支持的特殊文件 %s", archiveName))
				return nil
			}
			if differential || len(sourcePaths) > 1 {
				if _, exists := seen[archiveName]; exists {
					return fmt.Errorf("多个备份源包含同名归档条目 %q，请拆分任务或更改源路径", archiveName)
				}
				seen[archiveName] = struct{}{}
			}

			if differential {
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

			header, err := tar.FileInfoHeader(currentInfo, entry.LinkTarget)
			if err != nil {
				return err
			}
			header.Name = archiveName
			// 默认 tar 会把文件时间舍入到整秒，写回后会被下一次差异备份判为变更。
			header.Format = tar.FormatPAX
			if err := tw.WriteHeader(header); err != nil {
				return err
			}

			if entry.LinkTarget != "" {
				fileCount++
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

// baselineHasExcludedDirectory 检查显式目录，以及同名源目录合并时
// 只通过子条目体现的隐式目录。每个祖先最多匹配一次。
func baselineHasExcludedDirectory(base Manifest, excludes []string, rootCount map[string]int, hasDotRoot bool) bool {
	checked := make(map[string]struct{})
	excludeDot := hasDotRoot && shouldExcludeEntry(".", true, excludes)
	for _, entry := range base.Entries {
		// "." 归档根本身不在清单里。只有清单中存在不属于具名源的
		// 条目，才说明旧基线仍包含该根的内容。对于多个同名具名源，
		// 它们也省略根条目；此时显式的顶层条目只能来自 "."。
		top, _, _ := strings.Cut(entry.Path, "/")
		if excludeDot && (rootCount[top] == 0 || (rootCount[top] > 1 && entry.Path == top)) {
			return true
		}

		dir := entry.Path
		if !entry.IsDir {
			dir = archiveParent(dir)
		}
		for ; dir != ""; dir = archiveParent(dir) {
			if _, ok := checked[dir]; ok {
				break
			}
			if shouldExcludeEntry(dir, true, excludes) {
				return true
			}
			checked[dir] = struct{}{}
		}
	}
	return false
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
		// 末尾的 / 只限定条目类型，归档中的目录名本身不带 /。
		if dirPattern, dirOnly := strings.CutSuffix(pattern, "/"); dirOnly {
			if !isDir {
				continue
			}
			pattern = dirPattern
		}
		if matched, _ := path.Match(pattern, relPath); matched {
			return true
		}
		if matched, _ := path.Match(pattern, base); matched {
			return true
		}
		if isDir && pattern == base {
			return true
		}
	}
	return false
}
