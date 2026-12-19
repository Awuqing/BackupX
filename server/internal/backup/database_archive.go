package backup

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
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
