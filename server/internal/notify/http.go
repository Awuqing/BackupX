package notify

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// NewDeliveryClient 只允许直达已配置的接收方，防止签名、凭据或正文随跳转发往其他地址。
func NewDeliveryClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// DeliverHTTP 返回可记录的错误。原始请求地址、网络错误和响应正文中都可能含有凭据。
func DeliverHTTP(client *http.Client, request *http.Request) error {
	response, err := client.Do(request)
	if err != nil {
		if cause := request.Context().Err(); cause != nil {
			return cause
		}
		var requestErr *url.Error
		if errors.As(err, &requestErr) && requestErr.Timeout() {
			return errors.New("delivery request timed out")
		}
		return errors.New("delivery request failed")
	}
	if err := response.Body.Close(); err != nil {
		return errors.New("close delivery response failed")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("delivery returned status %d", response.StatusCode)
	}
	return nil
}
