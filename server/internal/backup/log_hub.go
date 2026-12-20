package backup

import (
	"fmt"
	"sync"
	"time"
)

type LogHub struct {
	mu      sync.RWMutex
	streams map[uint]*logStreamState
}

type logStreamState struct {
	nextSequence int64
	lastProgress map[string]time.Time
	events       []LogEvent
	subscribers  map[int]chan LogEvent
	nextSubID    int
}

// 仅为活跃任务缓存最近的事件。完成后的完整文本日志由记录详情提供。
const maxLogHistory = 2048

func (state *logStreamState) push(event LogEvent) {
	if len(state.events) == maxLogHistory {
		// 分批淘汰，避免每个新事件都移动整个切片。
		state.events = state.events[maxLogHistory/4:]
	}
	state.events = append(state.events, event)
	for _, subscriber := range state.subscribers {
		// 即使客户端跟不上，也保留最后一个位置发送完成状态。
		if len(subscriber) < cap(subscriber)-1 {
			subscriber <- event
		}
	}
}

func NewLogHub() *LogHub {
	return &LogHub{streams: make(map[uint]*logStreamState)}
}

func (h *LogHub) Append(recordID uint, level, message string) LogEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.ensureState(recordID)
	state.nextSequence++
	event := LogEvent{RecordID: recordID, Sequence: state.nextSequence, Level: level, Message: message, Timestamp: time.Now().UTC(), Status: "running"}
	state.push(event)
	return event
}

func (h *LogHub) Snapshot(recordID uint) []LogEvent {
	h.mu.RLock()
	defer h.mu.RUnlock()
	state, ok := h.streams[recordID]
	if !ok {
		return nil
	}
	result := make([]LogEvent, len(state.events))
	copy(result, state.events)
	return result
}

func (h *LogHub) Subscribe(recordID uint, buffer int) (<-chan LogEvent, func()) {
	if buffer <= 0 {
		buffer = 32
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.ensureState(recordID)
	state.nextSubID++
	id := state.nextSubID
	// 回放在返回前进行，必须容纳整段历史，并为实时消息和终态各留空间。
	channel := make(chan LogEvent, len(state.events)+buffer+1)
	for _, event := range state.events {
		channel <- event
	}
	state.subscribers[id] = channel
	cancel := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		stream, ok := h.streams[recordID]
		if !ok || stream != state {
			return
		}
		subscriber, ok := stream.subscribers[id]
		if !ok {
			return
		}
		delete(stream.subscribers, id)
		close(subscriber)
		if len(stream.subscribers) == 0 && len(stream.events) == 0 {
			delete(h.streams, recordID)
		}
	}
	return channel, cancel
}

func (h *LogHub) Complete(recordID uint, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.streams[recordID]
	if state == nil {
		return
	}
	delete(h.streams, recordID)
	state.nextSequence++
	event := LogEvent{RecordID: recordID, Sequence: state.nextSequence, Level: "info", Message: "stream completed", Timestamp: time.Now().UTC(), Completed: true, Status: status}
	for _, subscriber := range state.subscribers {
		subscriber <- event
		close(subscriber)
	}
}

// AppendProgress 按记录和目标分别节流，每 500ms 最多一次，最终值始终推送。
func (h *LogHub) AppendProgress(recordID uint, progress ProgressInfo) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.ensureState(recordID)

	// 节流：距上次 progress 事件不足 500ms 且未完成则跳过（100% 始终推送）
	now := time.Now().UTC()
	isFinal := progress.Percent >= 100
	if state.lastProgress == nil {
		state.lastProgress = make(map[string]time.Time)
	}
	if !isFinal && now.Sub(state.lastProgress[progress.TargetName]) < 500*time.Millisecond {
		return
	}
	state.lastProgress[progress.TargetName] = now

	state.nextSequence++
	event := LogEvent{
		RecordID:  recordID,
		Sequence:  state.nextSequence,
		Level:     "progress",
		Message:   fmt.Sprintf("上传进度: %.1f%%", progress.Percent),
		Timestamp: now,
		Status:    "running",
		Progress:  &progress,
	}
	state.push(event)
}

func (h *LogHub) ensureState(recordID uint) *logStreamState {
	state, ok := h.streams[recordID]
	if ok {
		return state
	}
	state = &logStreamState{subscribers: make(map[int]chan LogEvent)}
	h.streams[recordID] = state
	return state
}
