package notify

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"net/mail"
	"strings"
	"testing"
)

func decodeSMTPMessage(t *testing.T, raw []byte) (mail.Header, string) {
	t.Helper()
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if message.Header.Get("Content-Transfer-Encoding") != "base64" {
		t.Fatalf("missing transfer encoding: %v", message.Header)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, message.Body))
	if err != nil {
		t.Fatal(err)
	}
	return message.Header, string(body)
}

func TestBuildRawMessageStripsHeaderInjection(t *testing.T) {
	settings, err := parseSMTPSettings(smtpConfig(587))
	if err != nil {
		t.Fatal(err)
	}
	msg := Message{
		Title: strings.Repeat("备份失败", 20) + "\r\nBcc: other@example.org\r\n\r\n正文",
		Body:  strings.Repeat("正文第一行\n正文第二行\r\n.\r\n", 40),
	}
	raw := settings.buildRawMessage(msg)
	headers, body := decodeSMTPMessage(t, raw)
	if len(headers) != 6 || headers.Get("Bcc") != "" {
		t.Fatalf("unexpected headers: %v", headers)
	}
	for key, want := range map[string][]string{"From": {"from@example.org"}, "To": {"a@example.org", "b@example.org"}} {
		list, err := headers.AddressList(key)
		if err != nil || len(list) != len(want) {
			t.Fatalf("invalid %s: %v, %v", key, list, err)
		}
		for i, address := range list {
			if address.Address != want[i] || address.Name != "" {
				t.Errorf("unexpected %s address: %v", key, address)
			}
		}
	}
	if body != msg.Body {
		t.Fatalf("body mismatch: %q", body)
	}
	title, err := new(mime.WordDecoder).DecodeHeader(headers.Get("Subject"))
	if err != nil || title != sanitizeHeaderValue(msg.Title) {
		t.Fatalf("subject: %q, %v", title, err)
	}
	_, encoded, ok := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !ok {
		t.Fatal("missing header separator")
	}
	for line := range bytes.SplitSeq(encoded, []byte("\r\n")) {
		if len(line) > 76 {
			t.Fatal("overlong base64 line")
		}
	}
}

func TestSMTPRejectsMalformedAddresses(t *testing.T) {
	for _, field := range []string{"from", "to"} {
		for _, bad := range []string{"ops", "ops@example.org\r\n", "ops@example.org\nother@example.org", "Name <ops@example.org>", "ops\x00@example.org", "ops\u2028@example.org"} {
			config := smtpConfig(587)
			config[field] = bad
			if err := NewEmailNotifier().Validate(config); err == nil {
				t.Errorf("accepted invalid %s: %q", field, bad)
			}
		}
	}
}

func TestSanitizeHeaderValue(t *testing.T) {
	cases := map[string]string{
		"  normal  ":       "normal",
		"a\r\nb":           "ab",
		"x\ny\rz":          "xyz",
		"no-control-chars": "no-control-chars",
	}
	for in, want := range cases {
		if got := sanitizeHeaderValue(in); got != want {
			t.Errorf("sanitizeHeaderValue(%q) = %q, want %q", in, got, want)
		}
	}
}
