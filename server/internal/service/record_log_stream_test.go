package service

import (
	"backupx/server/internal/backup"
	"testing"
)

func TestSubscribeRecordLogsHandlesFinishedAndRacingRecords(t *testing.T) {
	hub := backup.NewLogHub()
	for _, status := range []string{"running", "failed"} {
		stream, cancel, err := subscribeRecordLogs(hub, 3, 1, func() (string, error) {
			if status == "running" {
				hub.Complete(3, "failed")
			}
			return status, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case event, ok := <-stream:
			if !ok || !event.Completed || event.Status != "failed" {
				t.Fatalf("lost final event: %+v", event)
			}
		default:
			t.Fatal("subscription left waiting on an already completed record")
		}
		cancel()
	}
}
