package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	child, openErr := root.OpenRoot(relative)
	closeErr := root.Close()
	if openErr != nil {
		return nil, errors.Join(openErr, closeErr)
	}
	if closeErr != nil {
		return nil, errors.Join(closeErr, child.Close())
	}
	return child, nil
}
