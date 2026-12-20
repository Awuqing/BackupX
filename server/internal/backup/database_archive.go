package backup

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// HANA 卷和 PITR 日志可能很大，单个文件传输期间也应响应取消。
type archiveReader struct {
	ctx    context.Context
	source io.Reader
}

func (r archiveReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}

func packageBackupFiles(ctx context.Context, sourceDir, targetPath string, writer LogWriter) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := os.OpenRoot(sourceDir)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(targetPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.Join(err, root.Close())
	}
	count, err := writeDatabaseArchive(ctx, root.FS(), file)
	if err := errors.Join(err, file.Close(), root.Close(), ctx.Err()); err != nil {
		return errors.Join(err, os.Remove(targetPath))
	}
	writer.WriteLine(fmt.Sprintf("已打包 %d 个备份文件", count))
	return nil
}

func writeDatabaseArchive(ctx context.Context, source fs.FS, dst io.Writer) (count int, err error) {
	tw := tar.NewWriter(dst)
	defer func() { err = errors.Join(err, tw.Close()) }()
	err = fs.WalkDir(source, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() && (!info.Mode().IsRegular() || info.Size() <= 0) {
			return fmt.Errorf("数据库备份文件为空或类型不受支持: %s", name)
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = name
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		file, err := source.Open(name)
		if err != nil {
			return err
		}
		written, copyErr := io.Copy(tw, archiveReader{ctx, file})
		if err := errors.Join(copyErr, file.Close()); err != nil {
			return err
		}
		if written != info.Size() {
			return fmt.Errorf("数据库备份文件大小发生变化: %s", name)
		}
		count++
		return nil
	})
	if err == nil && count == 0 {
		err = errors.New("备份目录中未找到数据库文件")
	}
	return count, err
}

// 数据库归档仅包含 BackupX 生成的普通文件和目录。校验和恢复共用同一套读取规则。
func walkDatabaseArchive(ctx context.Context, archive string, visit func(name string, size int64, body io.Reader) error) (err error) {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	tr := tar.NewReader(file)
	seen := make(map[string]struct{})
	files := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		before, err := file.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		header, err := tr.Next()
		if err == io.EOF {
			// archive/tar 也接受最后一项恰好结束在 EOF 的流。自有归档必须有两个结束块。
			after, seekErr := file.Seek(0, io.SeekCurrent)
			if seekErr != nil {
				return seekErr
			}
			if after-before < 1024 || after != info.Size() {
				return errors.New("数据库归档结束块缺失或尾部有多余数据")
			}
			if files == 0 {
				return errors.New("数据库归档不含备份文件")
			}
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("读取数据库归档条目: %w", err)
		}
		rel := header.Name
		if header.Typeflag == tar.TypeDir {
			rel = strings.TrimSuffix(rel, "/")
		}
		name, err := filepath.Localize(rel)
		if err != nil || rel == "." || strings.Contains(rel, "\\") || !filepath.IsLocal(name) {
			return fmt.Errorf("数据库归档路径无效: %q", rel)
		}
		if _, exists := seen[name]; exists {
			return fmt.Errorf("数据库归档路径重复: %q", rel)
		}
		seen[name] = struct{}{}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if (header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA) || header.Size <= 0 {
			return fmt.Errorf("数据库归档条目为空或类型不受支持: %q", rel)
		}
		if err := visit(name, header.Size, archiveReader{ctx, tr}); err != nil {
			return err
		}
		files++
	}
}

// 只向本次恢复的私有目录写入新文件，调用方在恢复结束后回收该目录。
func extractTarArchive(ctx context.Context, archive, targetDir string) (err error) {
	root, err := os.OpenRoot(targetDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	return walkDatabaseArchive(ctx, archive, func(name string, size int64, body io.Reader) error {
		if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
			return err
		}
		dst, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		n, copyErr := io.Copy(dst, body)
		if err := errors.Join(copyErr, dst.Close()); err != nil {
			return err
		}
		if n != size {
			return io.ErrUnexpectedEOF
		}
		return nil
	})
}
