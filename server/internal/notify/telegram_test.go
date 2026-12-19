package notify

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestTelegramDeliveryOnlyContactsConfiguredAPIAndHidesToken(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusOK, http.StatusUnauthorized, 0} {
		n := NewTelegramNotifier()
		calls := 0
		n.client.Transport = webhookTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Host != "api.telegram.org" || req.URL.Path != "/botfixture-token/sendMessage" {
				t.Fatal("unexpected Telegram API")
			}
			if err := req.Body.Close(); err != nil {
				t.Fatal(err)
			}
			if status == 0 {
				return nil, errors.New("fixture-network")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://other.invalid/"}}, Body: http.NoBody, Request: req}, nil
		})
		err := n.Send(t.Context(), map[string]any{"botToken": "fixture-token", "chatId": "fixture-chat"}, Message{Body: "fixture-body"})
		if calls != 1 || (err == nil) != (status == http.StatusOK) || err != nil && strings.Contains(err.Error(), "fixture") {
			t.Fatalf("status %d requests %d unexpected result: %v", status, calls, err)
		}
	}
	err := NewTelegramNotifier().Send(t.Context(), map[string]any{"botToken": "fixture-%", "chatId": "fixture-chat"}, Message{})
	if err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatalf("unexpected malformed token result: %v", err)
	}
}
