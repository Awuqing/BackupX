package backup

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// archiveLinkTarget 用归档中的位置解析相对目标，再转换为本机相对路径。
// 不读取目标文件，也不将源机器的绝对路径带入恢复目录。
func archiveLinkTarget(name, target string) (string, error) {
	portable := strings.ReplaceAll(target, "\\", "/")
	if !ValidArchivePath(name) || target == "" || strings.ContainsRune(target, 0) || path.IsAbs(portable) || filepath.IsAbs(target) || filepath.VolumeName(target) != "" {
		return "", fmt.Errorf("invalid archive symlink %q", name)
	}
	// 同时按两种分隔符检查归档边界。还原时只转换宿主的路径分隔符，
	// Unix 上的反斜杠可能是文件名的一部分，不能把它改成另一条路径。
	if target != portable && !fs.ValidPath(path.Join(path.Dir(name), portable)) {
		return "", fmt.Errorf("symlink %q must stay inside the archive", name)
	}
	resolved := path.Join(path.Dir(name), filepath.ToSlash(target))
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
	if err := ensureRestoreParent(root, dir, 0o755); err != nil {
		return err
	}
	if info, err := root.Lstat(local); err == nil {
		if info.IsDir() {
			// 类型变化（目录→符号链接）：仅替换空目录，含其他文件的目录仍拒绝。
			if err := removeEmptyRestoreDir(root, local); err != nil {
				return fmt.Errorf("refuse to replace restore directory with symlink: %s", name)
			}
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
