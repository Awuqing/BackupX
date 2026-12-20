package notify

import (
	"net/mail"
	"strings"
	"testing"
)

func TestParseMailboxRoundTrip(t *testing.T) {
	for _, value := range []string{"ops+daily@example.org", "备份@例子.公司", "o'neil@example.net", "alerts@[127.0.0.1]"} {
		addr, err := ParseMailbox(value)
		if err != nil {
			t.Errorf("%q: %v", value, err)
			continue
		}
		decoded, err := mail.ParseAddress(addr.String())
		if err != nil || decoded.Name != "" || decoded.Address != value {
			t.Fatalf("unexpected header for %q: %v %v", value, decoded, err)
		}
	}
}

func TestParseMailboxRejectsAmbiguousRecipients(t *testing.T) {
	for _, value := range []string{
		"", "a@example.org,b@example.org", "a@example.org; b@example.org", "a@exam\u202eple.org",
		"ops\u200b@example.org", "ops\r\n@example.org", "ops\xff@example.org", "ops@example.org (comment)",
		"Ops <ops@example.org>", strings.Repeat("a", 246) + "@example.org",
	} {
		if _, err := ParseMailbox(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}
