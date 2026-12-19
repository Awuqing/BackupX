package notify

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func smtpConfig(port int) map[string]any {
	return map[string]any{"host": "relay.invalid", "port": port, "from": "from@example.org", "to": "a@example.org, b@example.org"}
}

func TestSMTPCancellationInterruptsGreetingAndTLS(t *testing.T) {
	for _, port := range []int{587, 465} {
		conn, peer := net.Pipe()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- sendSMTP(ctx, conn, smtpConfig(port), Message{Title: "fixture"}) }()
		if port == 465 {
			if err := peer.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, err := peer.Read(make([]byte, 8)); err != nil {
				t.Fatal(err)
			}
		}
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("port %d: %v", port, err)
			}
		case <-time.After(time.Second):
			t.Errorf("port %d: cancellation left the sender waiting", port)
		}
		if err := peer.Close(); err != nil {
			t.Error(err)
		}
	}
}

func TestSMTPValidatesDestinationBeforeDialing(t *testing.T) {
	mail := NewEmailNotifier()
	for _, port := range []int{0, 65536} {
		if mail.Validate(smtpConfig(port)) == nil {
			t.Fatalf("invalid port %d", port)
		}
	}
	config := smtpConfig(587)
	config["to"] = " , , "
	if mail.Validate(config) == nil {
		t.Fatal("accepted empty list")
	}
}
