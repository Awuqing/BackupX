package notify

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

type webhookTransport func(*http.Request) (*http.Response, error)

func (fn webhookTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestWebhookDoesNotFollowRedirectOrIncludeEndpointInErrors(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect, http.StatusNoContent, 0} {
		hook := NewWebhookNotifier()
		calls := 0
		hook.client.Transport = webhookTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Host != "delivery.invalid" || r.Header.Get("X-BackupX-Secret") != "header-fixture" {
				t.Fatal("wrong destination or credential")
			}
			if err := r.Body.Close(); err != nil {
				t.Fatal(err)
			}
			if status == 0 {
				return nil, errors.New("offline")
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://other.invalid/unexpected"}}, Body: http.NoBody, Request: r}, nil
		})
		err := hook.Send(t.Context(), map[string]any{"url": "https://delivery.invalid/path-fixture", "secret": "header-fixture"}, Message{Body: "body-fixture"})
		if calls != 1 || (err == nil) != (status == http.StatusNoContent) || err != nil && strings.Contains(err.Error(), "fixture") {
			t.Fatalf("status %d requests %d unexpected result: %v", status, calls, err)
		}
	}
}
