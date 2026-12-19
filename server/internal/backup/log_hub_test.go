package backup

import (
	"testing"
	"time"
)

func TestLogHubReplaysMoreThanBufferAndAlwaysDeliversCompletion(t *testing.T) {
	hub := NewLogHub()
	for i := 0; i < 130; i++ {
		hub.Append(1, "info", "history")
	}
	finished := make(chan []LogEvent, 1)
	go func() {
		stream, cancel := hub.Subscribe(1, 2)
		defer cancel()
		for i := 0; i < 10; i++ {
			hub.Append(1, "info", "new")
			hub.AppendProgress(1, ProgressInfo{Percent: 100})
		}
		hub.Complete(1, "success")
		hub.Complete(1, "failed")
		var events []LogEvent
		for e := range stream {
			events = append(events, e)
		}
		finished <- events
	}()
	select {
	case events := <-finished:
		if len(events) != 133 || events[129].Sequence != 130 || !events[132].Completed || events[132].Status != "success" {
			t.Fatalf("unexpected history or completion (count %d)", len(events))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("history replay or completion blocked the log hub")
	}
}

func TestLogHubAppendSubscribeAndComplete(t *testing.T) {
	hub := NewLogHub()
	channel, cancel := hub.Subscribe(1, 4)
	defer cancel()
	first := hub.Append(1, "info", "started")
	if first.Sequence != 1 || first.Message != "started" {
		t.Fatalf("unexpected first event: %#v", first)
	}
	snapshot := hub.Snapshot(1)
	if len(snapshot) != 1 {
		t.Fatalf("expected snapshot size 1, got %d", len(snapshot))
	}
	event := <-channel
	if event.Message != "started" {
		t.Fatalf("unexpected streamed event: %#v", event)
	}
	hub.Complete(1, "success")
	completeEvent := <-channel
	if !completeEvent.Completed || completeEvent.Status != "success" {
		t.Fatalf("unexpected completion event: %#v", completeEvent)
	}
}
