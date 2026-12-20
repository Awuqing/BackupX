package http

import (
	"io"
	"mime"
	"strconv"

	"backupx/server/internal/apperror"
	"backupx/server/internal/storage"
	"backupx/server/pkg/response"
	"github.com/gin-gonic/gin"
)

// 控制台和 Agent 均按实际归档长度传输，旧记录大小未知时交由 HTTP 分块。
func streamArtifact(c *gin.Context, reader io.ReadCloser, size int64, name string) {
	defer func() {
		if err := reader.Close(); err != nil {
			response.StreamError(c, "ARTIFACT_CLOSE_FAILED", storage.RedactError(err))
		}
	}()
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", "application/octet-stream")
	if size > 0 {
		c.Header("Content-Length", strconv.FormatInt(size, 10))
	}
	if name != "" {
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	written, err := io.Copy(c.Writer, reader)
	if err == nil && size > 0 && written != size {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		return
	}
	if c.Writer.Written() {
		response.StreamError(c, "ARTIFACT_STREAM_FAILED", storage.RedactError(err))
		return
	}
	c.Header("Content-Type", "")
	c.Header("Content-Length", "")
	c.Header("Content-Disposition", "")
	response.Error(c, apperror.Internal("ARTIFACT_STREAM_FAILED", "无法读取备份文件", storage.RedactError(err)))
}
