package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type WebhookNotifier struct {
	client *http.Client
}

func NewWebhookNotifier() *WebhookNotifier {
	return &WebhookNotifier{client: &http.Client{
		Timeout: 10 * time.Second,
		// 请求头和正文都可能含敏感数据，只投递到配置的接收方。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}
func (n *WebhookNotifier) Type() string { return "webhook" }

// 地址的路径和查询参数也可能包含机器人令牌。
func (n *WebhookNotifier) SensitiveFields() []string { return []string{"url", "secret"} }

func (n *WebhookNotifier) Validate(config map[string]any) error {
	raw := strings.TrimSpace(asString(config["url"]))
	if raw == "" {
		return fmt.Errorf("webhook url is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.New("webhook url is invalid")
	}
	// 仅允许 http/https，杜绝 file://、gopher:// 等可被用于 SSRF 的协议。
	if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return fmt.Errorf("webhook url must use http or https scheme")
	}
	return nil
}

func (n *WebhookNotifier) Send(ctx context.Context, config map[string]any, message Message) error {
	if err := n.Validate(config); err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"title": message.Title, "body": message.Body, "fields": message.Fields})
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(asString(config["url"])), bytes.NewReader(body))
	if err != nil {
		return errors.New("create webhook request failed")
	}
	request.Header.Set("Content-Type", "application/json")
	if secret := strings.TrimSpace(asString(config["secret"])); secret != "" {
		request.Header.Set("X-BackupX-Secret", secret)
	}
	response, err := n.client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var requestErr *url.Error
		if errors.As(err, &requestErr) && requestErr.Timeout() {
			return errors.New("webhook request timed out")
		}
		return errors.New("send webhook request failed")
	}
	if err := response.Body.Close(); err != nil {
		return fmt.Errorf("close webhook response: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("webhook response status: %d", response.StatusCode)
	}
	return nil
}
