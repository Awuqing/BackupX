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
	events       []LogEvent
	subscribers  map[int]chan LogEvent
	nextSubID    int
	completed    bool
	status       string
}

func NewLogHub() *LogHub {
	return &LogHub{streams: make(map[uint]*logStreamState)}
}

func (h *LogHub) Append(recordID uint, level, message string) LogEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.ensureState(recordID)
	state.nextSequence++
	event := LogEvent{RecordID: recordID, Sequence: state.nextSequence, Level: level, Message: message, Timestamp: time.Now().UTC(), Status: state.status}
	state.events = append(state.events, event)
	for _, subscriber := range state.subscribers {
		// 即使客户端跟不上，也保留最后一个位置发送完成状态。
		if len(subscriber) < cap(subscriber)-1 {
			subscriber <- event
		}
	}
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
	if state.completed {
		close(channel)
		return channel, func() {}
	}
	state.subscribers[id] = channel
	cancel := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		stream, ok := h.streams[recordID]
		if !ok {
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
	state := h.ensureState(recordID)
	if state.completed {
		return
	}
	state.completed = true
	state.status = status
	state.nextSequence++
	event := LogEvent{RecordID: recordID, Sequence: state.nextSequence, Level: "info", Message: "stream completed", Timestamp: time.Now().UTC(), Completed: true, Status: status}
	state.events = append(state.events, event)
	for id, subscriber := range state.subscribers {
		subscriber <- event
		close(subscriber)
		delete(state.subscribers, id)
	}
}

// AppendProgress 推送上传进度事件（节流：每个 recordID 每 500ms 最多一次，最终值始终推送）。
func (h *LogHub) AppendProgress(recordID uint, progress ProgressInfo) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.ensureState(recordID)

	// 节流：距上次 progress 事件不足 500ms 且未完成则跳过（100% 始终推送）
	now := time.Now().UTC()
	isFinal := progress.Percent >= 100
	if !isFinal && len(state.events) > 0 {
		last := state.events[len(state.events)-1]
		if last.Progress != nil && now.Sub(last.Timestamp) < 500*time.Millisecond {
			return
		}
	}

	state.nextSequence++
	event := LogEvent{
		RecordID:  recordID,
		Sequence:  state.nextSequence,
		Level:     "progress",
		Message:   fmt.Sprintf("上传进度: %.1f%%", progress.Percent),
		Timestamp: now,
		Status:    state.status,
		Progress:  &progress,
	}
	state.events = append(state.events, event)
	for _, subscriber := range state.subscribers {
		// 即使客户端跟不上，也保留最后一个位置发送完成状态。
		if len(subscriber) < cap(subscriber)-1 {
			subscriber <- event
		}
	}
}

func (h *LogHub) ensureState(recordID uint) *logStreamState {
	state, ok := h.streams[recordID]
	if ok {
		return state
	}
	state = &logStreamState{subscribers: make(map[int]chan LogEvent), status: "running"}
	h.streams[recordID] = state
	return state
}
