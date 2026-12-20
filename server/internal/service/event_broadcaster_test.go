package service

import (
	"context"
	"testing"
)

func TestEventBroadcasterSnapshotsFields(t *testing.T) {
	bus := NewEventBroadcaster()
	stream, cancel := bus.Subscribe(1)
	defer cancel()
	fields := map[string]any{"taskId": 5}
	if err := bus.Publish(context.Background(), "sla_violation", "SLA", "", fields); err != nil {
		t.Fatal(err)
	}
	fields["timestamp"] = "external"
	fields["taskId"] = 8
	select {
	case event := <-stream:
		if len(event.Fields) != 1 || event.Fields["taskId"] != 5 {
			t.Fatalf("event was changed after publishing: %+v", event)
		}
	default:
		t.Fatal("event not delivered")
	}
}
