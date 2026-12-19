package backup

import (
	"errors"
	"fmt"
	"os"
)

// 客户端配置只在命令执行期间存在，禁止将凭据放进参数列表或备份内容。
func withPrivateOptions(dir, pattern string, raw []byte, run func(string) error) (err error) {
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return fmt.Errorf("无法创建客户端临时配置: %w", err)
	}
	defer func() {
		if removeErr := os.Remove(file.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("无法清理客户端临时配置: %w", removeErr))
		}
	}()
	_, writeErr := file.Write(raw)
	if fileErr := errors.Join(writeErr, file.Close()); fileErr != nil {
		return fmt.Errorf("无法写入客户端临时配置: %w", fileErr)
	}
	return run(file.Name())
}
