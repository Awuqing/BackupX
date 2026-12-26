package backup

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// archiveLinkTarget 用归档中的位置解析相对目标，再转换为本机相对路径。
// 不读取目标文件，也不将源机器的绝对路径带入恢复目录。
func archiveLinkTarget(name, target string) (string, error) {
	relative := strings.ReplaceAll(target, "\\", "/")
	if !ValidArchivePath(name) || target == "" || strings.ContainsRune(target, 0) || path.IsAbs(relative) || filepath.IsAbs(target) || filepath.VolumeName(target) != "" {
		return "", fmt.Errorf("invalid archive symlink %q", name)
	}
	resolved := path.Join(path.Dir(name), relative)
	local, err := filepath.Localize(resolved)
	if err != nil || !filepath.IsLocal(local) {
		return "", fmt.Errorf("symlink %q must stay inside the archive", name)
	}
	link, err := filepath.Localize(name)
	if err != nil || !filepath.IsLocal(link) {
		return "", fmt.Errorf("invalid archive symlink %q", name)
	}
	return filepath.Rel(filepath.Dir(link), local)
}

// 不先删除目标。新链接准备完成后才替换旧条目，绝不覆盖现有目录。
func restoreArchiveLink(root *os.Root, name, target string) error {
	relative, err := archiveLinkTarget(name, target)
	if err != nil {
		return err
	}
	local, err := filepath.Localize(name)
	if err != nil {
		return err
	}
	dir := filepath.Dir(local)
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if info, err := root.Lstat(local); err == nil {
		if info.IsDir() {
			return fmt.Errorf("refuse to replace restore directory with symlink: %s", name)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp := filepath.Join(dir, ".backupx-link-"+rand.Text())
	if err := root.Symlink(relative, tmp); err != nil {
		return err
	}
	if err := root.Rename(tmp, local); err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}

// MatchesLinkTarget 比较恢复后链接本身的指向，不跟随链接，也允许目标尚未恢复。
func (entry ManifestEntry) MatchesLinkTarget(actual string) bool {
	expected, err := archiveLinkTarget(entry.Path, entry.LinkTarget)
	return err == nil && actual == expected
}
