package service

import (
	"strings"
	"time"

	"backupx/server/internal/apperror"
	"backupx/server/internal/backup"
)

// 先订阅再核对持久化状态，避免查询期间执行结束造成漏报。已结束的历史记录
// 直接发送终态，完整日志由记录详情提供，不依赖进程中的临时日志。
func subscribeRecordLogs(hub *backup.LogHub, id uint, buffer int, lookup func() (string, error)) (<-chan backup.LogEvent, func(), error) {
	if hub == nil {
		return nil, nil, apperror.New(503, "RECORD_STREAM_UNAVAILABLE", "实时日志暂不可用", nil)
	}
	stream, cancel := hub.Subscribe(id, buffer)
	status, err := lookup()
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if status == "running" {
		return stream, cancel, nil
	}
	cancel()
	end := make(chan backup.LogEvent, 1)
	end <- backup.LogEvent{RecordID: id, Level: "info", Completed: true, Status: status, Timestamp: time.Now().UTC(), Message: "stream completed"}
	close(end)
	return end, func() {}, nil
}

func appendAgentLogs(hub *backup.LogHub, id uint, content string) {
	if hub == nil || content == "" {
		return
	}
	for line := range strings.SplitSeq(content, "\n") {
		message := strings.TrimRight(line, "\r")
		if strings.TrimSpace(message) != "" {
			hub.Append(id, "info", message)
		}
	}
}
