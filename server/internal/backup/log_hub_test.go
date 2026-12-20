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

func TestLogHubReleasesCompletedAndEmptyStreams(t *testing.T) {
	hub := NewLogHub()
	_, oldCancel := hub.Subscribe(1, 1)
	for i := 0; i < maxLogHistory*2; i++ {
		hub.Append(1, "info", "line")
	}
	events := hub.Snapshot(1)
	if len(events) > maxLogHistory || events[len(events)-1].Sequence != maxLogHistory*2 {
		t.Fatalf("invalid recent events: %d", len(events))
	}
	hub.Complete(1, "success")
	if len(hub.streams) != 0 {
		t.Fatal("completed history was retained")
	}
	_, cancel := hub.Subscribe(1, 2)
	oldCancel()
	if len(hub.streams) != 1 {
		t.Fatal("a stale cancellation closed the new subscription")
	}
	cancel()
	if len(hub.streams) != 0 {
		t.Fatal("empty subscription was retained")
	}
}

func TestLogHubKeepsProgressForConcurrentDestinations(t *testing.T) {
	hub := NewLogHub()
	for _, name := range []string{"primary", "mirror"} {
		hub.AppendProgress(3, ProgressInfo{TargetName: name, Percent: 10})
	}
	hub.Append(3, "info", "copy in progress")
	hub.AppendProgress(3, ProgressInfo{TargetName: "primary", Percent: 12})
	hub.AppendProgress(3, ProgressInfo{TargetName: "mirror", Percent: 100})
	events := hub.Snapshot(3)
	if len(events) != 4 || events[1].Progress == nil || events[1].Progress.TargetName != "mirror" || events[3].Progress.Percent != 100 {
		t.Fatalf("unexpected progress sequence: %+v", events)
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
