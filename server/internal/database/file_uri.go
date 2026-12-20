package database

import (
	"net/url"
	"path/filepath"
	"strings"
)

// FileURI 仅接收本地文件名。将盘符置于路径中，避免被 SQLite 解析成 URI 主机名。
func FileURI(filename string) (*url.URL, error) {
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return nil, err
	}
	path := filepath.ToSlash(absolute)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return &url.URL{Scheme: "file", Path: path}, nil
}
