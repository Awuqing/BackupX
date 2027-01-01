package notify

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNotifyLifecycleRegistry(t *testing.T) {
	var r Registry
	r.Register(nil)
	r.Register(NewWebhookNotifier())
	r.Register(NewEmailNotifier())
	r.Register(NewTelegramNotifier())
	r.Register(NewEmailNotifier())
	if !slices.Equal(r.Types(), []string{"email", "telegram", "webhook"}) {
		t.Fatal("expected sorted unique notification types")
	}
	if len(r.SensitiveFields("unknown")) != 0 || r.Validate("unknown", nil) == nil || r.Send(t.Context(), "unknown", nil, Message{}) == nil {
		t.Fatal("unknown notifier was accepted")
	}
	for _, port := range []any{int64(587), " 587 ", float64(587)} {
		config := smtpConfig(587)
		config["port"] = port
		if err := r.Validate("email", config); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		kind   string
		config map[string]any
	}{
		{"email", map[string]any{"host": "relay.invalid", "port": false}},
		{"webhook", nil},
		{"webhook", map[string]any{"url": "https://%"}},
		{"webhook", map[string]any{"url": "missing-host"}},
		{"telegram", map[string]any{"chatId": "room"}},
	} {
		if r.Validate(tc.kind, tc.config) == nil || r.Send(t.Context(), tc.kind, tc.config, Message{}) == nil {
			t.Fatalf("incomplete %s configuration accepted", tc.kind)
		}
	}
	if validateRequiredConfig(map[string]any{"to": "recipient"}, "to") != nil || validateRequiredConfig(map[string]any{"to": "  "}, "to") == nil {
		t.Fatal("required text should ignore surrounding whitespace")
	}
}

type failedDeliveryBody struct{ io.Reader }

func (failedDeliveryBody) Close() error { return io.ErrUnexpectedEOF }

func TestNotifyLifecycleDeliveryErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name    string
		ctx     context.Context
		failure error
		want    string
	}{
		{"request cancelled", ctx, context.Canceled, "context canceled"},
		{"transport timeout", t.Context(), context.DeadlineExceeded, "delivery request timed out"},
		{"response close", t.Context(), nil, "close delivery response failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := NewWebhookNotifier()
			n.client.Transport = webhookTransport(func(req *http.Request) (*http.Response, error) {
				_ = req.Body.Close()
				if tc.failure != nil {
					return nil, tc.failure
				}
				return &http.Response{StatusCode: 202, Body: failedDeliveryBody{strings.NewReader("")}}, nil
			})
			err := n.Send(tc.ctx, map[string]any{"url": "https://delivery.invalid/events"}, Message{Title: "test"})
			if err == nil || err.Error() != tc.want {
				t.Fatalf("delivery error = %v, want %s", err, tc.want)
			}
		})
	}
	n := NewWebhookNotifier()
	n.client.Transport = webhookTransport(func(*http.Request) (*http.Response, error) {
		t.Error("unencodable notification reached transport")
		return nil, errors.New("unexpected delivery")
	})
	err := n.Send(t.Context(), map[string]any{"url": "https://delivery.invalid/"}, Message{Fields: map[string]any{"unsupported": make(chan int)}})
	if err == nil || !strings.Contains(err.Error(), "marshal webhook") {
		t.Fatalf("expected encoding error: %v", err)
	}
}

func TestNotifyLifecycleSMTPRefusal(t *testing.T) {
	for _, stage := range []string{"hello", "from", "recipient", "data"} {
		t.Run(stage, func(t *testing.T) {
			settings, err := parseSMTPSettings(smtpConfig(587))
			if err != nil {
				t.Fatal(err)
			}
			client, peer := net.Pipe()
			if err := peer.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
				t.Fatal(err)
			}
			server := textproto.NewConn(peer)
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			sent := make(chan error, 1)
			go func() { sent <- sendSMTP(ctx, client, settings, Message{Title: "notice"}) }()
			if err := server.PrintfLine("220 relay"); err != nil {
				t.Fatal(err)
			}
			for _, step := range []struct{ verb, stage string }{
				{"EHLO", "hello"}, {"MAIL", "from"}, {"RCPT", "recipient"}, {"RCPT", "recipient"}, {"DATA", "data"},
			} {
				line, err := server.ReadLine()
				if err != nil || !strings.HasPrefix(line, step.verb) {
					t.Fatalf("expected %s: %v", step.verb, err)
				}
				if step.stage != stage {
					if err := server.PrintfLine("250 ok"); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if err := server.PrintfLine("550 declined"); err != nil {
					t.Fatal(err)
				}
				if stage == "hello" {
					if fallback, err := server.ReadLine(); err != nil || !strings.HasPrefix(fallback, "HELO") {
						t.Fatalf("expected HELO fallback: %v", err)
					}
					if err := server.PrintfLine("550 declined"); err != nil {
						t.Fatal(err)
					}
				}
				break
			}
			if err := <-sent; err == nil || !strings.Contains(err.Error(), "smtp "+stage+":") || !strings.Contains(err.Error(), "550") {
				t.Fatalf("expected SMTP refusal at %s: %v", stage, err)
			}
		})
	}
}
