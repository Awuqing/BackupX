package backup

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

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
			err := restoreRegularFile(ctx, root, targetPath, os.FileMode(header.Mode).Perm(), header.ModTime, func(dst io.Writer) error {
				_, copyErr := io.Copy(dst, tr)
				return copyErr
			})
			if err != nil {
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
