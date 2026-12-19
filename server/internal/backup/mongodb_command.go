package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Database Tools 100.3.0 起支持 --config。凭据仅写入本次进程专用的 0600 文件。
func (r *MongoDBRunner) runTool(ctx context.Context, tool string, args []string, task TaskSpec, dir string, options CommandOptions) (err error) {
	db := task.Database
	if strings.TrimSpace(db.User) != "" && db.Password != "" {
		raw, encodeErr := yaml.Marshal(map[string]string{"password": db.Password})
		if encodeErr != nil {
			return errors.New("无法编码 MongoDB 客户端凭据")
		}
		file, createErr := os.CreateTemp(dir, "backupx-mongo-*.yaml")
		if createErr != nil {
			return fmt.Errorf("无法创建 MongoDB 临时配置: %w", createErr)
		}
		defer func() {
			if removeErr := os.Remove(file.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("无法清理 MongoDB 临时配置: %w", removeErr))
			}
		}()
		_, writeErr := file.Write(raw)
		if fileErr := errors.Join(writeErr, file.Close()); fileErr != nil {
			return fmt.Errorf("无法写入 MongoDB 临时配置: %w", fileErr)
		}
		args = append(args, "--config", file.Name())
	}
	// 解析错误可能带出凭据。无凭据的导出保留原有进度日志。
	if db.Password != "" || options.Stderr == nil {
		options.Stderr = io.Discard
	}
	if runErr := r.executor.Run(ctx, tool, args, options); runErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s 执行失败，请检查命令版本（Database Tools 100.3.0+）、连接、权限和磁盘空间", tool)
	}
	return nil
}
