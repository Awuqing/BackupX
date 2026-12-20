package storage

import (
	"context"
	"crypto/tls"
	"errors"
	"io/fs"
	"net"
	"syscall"
)

// 后端错误可能带有完整连接串、请求 URL 或远端响应。只向记录和日志提供固定诊断，
// 保留错误链供重试、缺失对象判断与取消处理使用。
type providerError struct {
	cause   error
	message string
}

func (e *providerError) Error() string { return e.message }
func (e *providerError) Unwrap() error { return e.cause }

const (
	failed      = "存储操作失败，请检查连接配置、凭据和目录权限"
	timeout     = "存储连接超时，请检查网络和服务状态"
	cancelled   = "存储操作已取消"
	dns         = "无法解析存储主机名，请检查地址和 DNS"
	refused     = "存储服务拒绝连接，请检查端口和服务状态"
	certificate = "无法验证存储服务的 TLS 证书，请检查域名与证书链"
	denied      = "无权访问存储，请检查凭据和目录权限"
	missing     = "找不到存储路径或对象"
	diskFull    = "存储空间不足"
)

func RedactError(err error) error {
	if err == nil {
		return nil
	}
	var networkErr net.Error
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	message := failed
	switch {
	case errors.Is(err, context.Canceled):
		message = cancelled
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkErr) && networkErr.Timeout():
		message = timeout
	case errors.As(err, &dnsErr):
		message = dns
	case errors.As(err, &certErr):
		message = certificate
	case errors.Is(err, syscall.ECONNREFUSED):
		message = refused
	case errors.Is(err, fs.ErrPermission):
		message = denied
	case errors.Is(err, fs.ErrNotExist):
		message = missing
	case errors.Is(err, syscall.ENOSPC):
		message = diskFull
	}
	return &providerError{cause: err, message: message}
}

// TestMessage 同样保护升级前已保存的原始后端错误。
func TestMessage(status, text string) string {
	switch status {
	case "success":
		return "连接成功"
	case "failed":
		switch text {
		case timeout, cancelled, dns, refused, certificate, denied, missing, diskFull:
			return text
		}
		return failed
	}
	return ""
}
