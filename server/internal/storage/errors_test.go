package storage

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"testing"
)

func TestStorageErrorsRetainCausesWithoutExposingConnectionDetails(t *testing.T) {
	for _, tc := range []struct {
		cause error
		want  string
	}{
		{context.DeadlineExceeded, timeout}, {context.Canceled, cancelled}, {syscall.ECONNREFUSED, refused}, {&net.DNSError{Name: "private-marker"}, dns}, {errors.New("remote returned private-marker"), failed},
	} {
		err := RedactError(fmt.Errorf("client with private-marker: %w", tc.cause))
		if !errors.Is(err, tc.cause) || err.Error() != tc.want || strings.Contains(err.Error(), "private-marker") || TestMessage("failed", err.Error()) != tc.want {
			t.Fatal("unsafe or unclassifiable diagnostic")
		}
	}
	if RedactError(nil) != nil || TestMessage("failed", "private-marker") != failed || TestMessage("unknown", "private-marker") != "" {
		t.Fatal("unsafe legacy status")
	}
}
