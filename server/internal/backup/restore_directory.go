package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ValidateRestoreDirectory 在清理路径前检查用户指定的目标，禁止父目录跳转。
func ValidateRestoreDirectory(target string) error {
	if !filepath.IsAbs(target) || strings.ContainsRune(target, 0) || strings.Contains(filepath.VolumeName(target), "..") {
		return errors.New("expected an absolute restore directory")
	}
	for part := range strings.SplitSeq(filepath.ToSlash(target), "/") {
		if part == ".." {
			return errors.New("restore directory must not contain parent references")
		}
	}
	return nil
}

// ValidateNewRestoreDirectory 仅做无写入预检。排队期间其他任务仍可能占用该名称，
// 执行时必须另外通过 Mkdir 独占创建最终一级，不能用预检结果代替创建。
func ValidateNewRestoreDirectory(target string) (err error) {
	if err := ValidateRestoreDirectory(target); err != nil {
		return err
	}
	target = filepath.Clean(target)
	if target == filepath.Dir(target) {
		return os.ErrExist
	}
	parent, err := openRestoreRoot(filepath.Dir(target), false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	_, err = parent.Lstat(filepath.Base(target))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		return os.ErrExist
	}
	return err
}

func openFileRestoreRoot(task TaskSpec) (*os.Root, error) {
	if !task.NewDirectoryOnly {
		target, err := fileRestoreDirectory(task)
		if err != nil {
			return nil, err
		}
		return openRestoreRoot(target, true)
	}
	target := strings.TrimSpace(task.RestoreTargetPath)
	if err := ValidateRestoreDirectory(target); err != nil {
		return nil, err
	}
	target = filepath.Clean(target)
	if target == filepath.Dir(target) {
		return nil, os.ErrExist
	}
	parent, err := openRestoreRoot(filepath.Dir(target), true)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(target)
	if err := parent.Mkdir(name, 0o700); err != nil {
		return nil, errors.Join(fmt.Errorf("无法创建新的恢复目录，目标可能已被占用：%w", err), parent.Close())
	}
	return openRestoreChild(parent, name)
}

func openRestoreChild(parent *os.Root, name string) (*os.Root, error) {
	child, openErr := parent.OpenRoot(name)
	closeErr := parent.Close()
	if openErr != nil {
		return nil, errors.Join(openErr, closeErr)
	}
	if closeErr != nil {
		return nil, errors.Join(closeErr, child.Close())
	}
	return child, nil
}

func fileRestoreDirectory(task TaskSpec) (string, error) {
	if target := strings.TrimSpace(task.RestoreTargetPath); target != "" {
		if err := ValidateRestoreDirectory(target); err != nil {
			return "", err
		}
		return filepath.Clean(target), nil
	}
	source := task.SourcePath
	if len(task.SourcePaths) > 0 {
		source = task.SourcePaths[0]
	}
	if strings.TrimSpace(source) == "" {
		return "", errors.New("restore source path is required when no restore target is provided")
	}
	return filepath.Abs(filepath.Dir(filepath.Clean(strings.TrimSpace(source))))
}

// 从卷根目录逐级进入，后续操作仅使用目标目录句柄和本地相对路径。
// 提交前的检查不得创建目录，只有实际恢复才允许创建。
func openRestoreRoot(target string, create bool) (*os.Root, error) {
	if err := ValidateRestoreDirectory(target); err != nil {
		return nil, err
	}
	clean := filepath.Clean(target)
	volume := filepath.VolumeName(clean)
	relative := strings.TrimLeft(strings.TrimPrefix(clean, volume), string(filepath.Separator))
	if relative != "" && !filepath.IsLocal(relative) {
		return nil, errors.New("restore target is not local to its volume")
	}
	root, err := os.OpenRoot(volume + string(filepath.Separator))
	if err != nil {
		return nil, fmt.Errorf("open restore volume: %w", err)
	}
	if relative == "" {
		return root, nil
	}
	if create {
		if err := root.MkdirAll(relative, 0o755); err != nil {
			return nil, errors.Join(fmt.Errorf("create restore directory: %w", err), root.Close())
		}
	}
	return openRestoreChild(root, relative)
}

type directoryMetadata struct {
	path     string
	mode     os.FileMode
	modified time.Time
}

// 目录只有在子项写完后才能恢复时间和只读权限。按归档名逆序确保子目录在前，
// 不依赖全量和差异归档中目录出现的先后顺序。
func restoreDirectoryMetadata(ctx context.Context, root *os.Root, dirs []directoryMetadata) error {
	slices.SortFunc(dirs, func(a, b directoryMetadata) int { return strings.Compare(b.path, a.path) })
	for _, dir := range dirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !dir.modified.IsZero() {
			if err := root.Chtimes(dir.path, dir.modified, dir.modified); err != nil {
				return fmt.Errorf("restore timestamp for %s: %w", dir.path, err)
			}
		}
		if err := root.Chmod(dir.path, dir.mode.Perm()); err != nil {
			return fmt.Errorf("restore mode for %s: %w", dir.path, err)
		}
	}
	return nil
}
