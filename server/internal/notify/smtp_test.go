package notify

import (
	"context"
	"errors"
	"net"
	"net/textproto"
	"strings"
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
		settings, err := parseSMTPSettings(smtpConfig(port))
		if err != nil {
			t.Fatal(err)
		}
		go func() { done <- sendSMTP(ctx, conn, settings, Message{Title: "fixture"}) }()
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

func TestSMTPDeliveryAndNegotiation(t *testing.T) {
	for _, scenario := range []string{"success", "refuse-auth", "wait-data", "starttls"} {
		t.Run(scenario, func(t *testing.T) {
			config := smtpConfig(587)
			if scenario == "refuse-auth" {
				config["username"] = "sender"
				config["password"] = "fixture"
			}
			conn, peer := net.Pipe()
			if err := peer.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			server := textproto.NewConn(peer)
			defer func() {
				if err := server.Close(); err != nil {
					t.Error(err)
				}
			}()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			done := make(chan error, 1)
			settings, err := parseSMTPSettings(config)
			if err != nil {
				t.Fatal(err)
			}
			go func() { done <- sendSMTP(ctx, conn, settings, Message{Title: "fixture", Body: "hello\n.line two"}) }()
			reply := func(text string) {
				t.Helper()
				if err := server.PrintfLine("%s", text); err != nil {
					t.Fatalf("reply %s: %v", text, err)
				}
			}
			read := func(want string) {
				t.Helper()
				line, err := server.ReadLine()
				if err != nil || line != want {
					t.Fatalf("expected %q got %q: %v", want, line, err)
				}
			}
			reply("220 relay")
			read("EHLO localhost")
			if scenario == "starttls" {
				reply("250-relay")
				reply("250 STARTTLS")
				read("STARTTLS")
				reply("454 TLS unavailable")
				if err := <-done; err == nil || !strings.Contains(err.Error(), "starttls") {
					t.Fatalf("ignored failed upgrade: %v", err)
				}
				return
			}
			reply("250 relay")
			if scenario == "refuse-auth" {
				if err := <-done; err == nil || !strings.Contains(err.Error(), "AUTH") {
					t.Fatalf("continued without AUTH: %v", err)
				}
				return
			}
			read("MAIL FROM:<from@example.org>")
			reply("250 ok")
			for _, to := range []string{"a@example.org", "b@example.org"} {
				read("RCPT TO:<" + to + ">")
				reply("250 ok")
			}
			read("DATA")
			reply("354 send")
			data, err := server.ReadDotBytes()
			if err != nil {
				t.Fatal(err)
			}
			headers, body := decodeSMTPMessage(t, data)
			if body != "hello\n.line two" || headers.Get("To") != "<a@example.org>, <b@example.org>" || headers.Get("From") != "<from@example.org>" {
				t.Fatalf("SMTP message: %v %q", headers, body)
			}
			if scenario == "wait-data" {
				cancel()
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("DATA cancellation: %v", err)
				}
				return
			}
			reply("250 delivered")
			read("QUIT")
			reply("221 bye")
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
