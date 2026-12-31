package agent

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type agentTestStream struct {
	io.Reader
	closed   bool
	closeErr error
}

func (s *agentTestStream) Close() error {
	s.closed = true
	return s.closeErr
}

type failedAgentRead struct{ err error }

func (r failedAgentRead) Read([]byte) (int, error) { return 0, r.err }

func TestMasterClientRelayStreamOwnership(t *testing.T) {
	ctx := t.Context()
	client := NewMasterClient("https://master.invalid", "fixture", false)
	readErr := errors.New("response cut short")
	closeErr := errors.New("response close failed")
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		body := &agentTestStream{Reader: failedAgentRead{readErr}, closeErr: closeErr}
		client.httpClient.Transport = flowTransport(func(r *http.Request) (*http.Response, error) {
			if method != r.Method || r.Header.Get("X-Agent-Token") != "fixture" {
				t.Fatalf("bad request: %s", r.Method)
			}
			status := 200
			if method == http.MethodGet {
				status = 503
			}
			return &http.Response{StatusCode: status, Body: body}, nil
		})
		var err error
		if method == http.MethodPut {
			file := &agentTestStream{Reader: strings.NewReader("object")}
			err = client.UploadArtifact(ctx, 3, 2, "archive.tar", 6, "checksum", file)
			if file.closed {
				t.Fatal("upload closed the executor's file")
			}
		} else {
			var stream io.ReadCloser
			stream, err = client.DownloadRestoreArtifact(ctx, 3)
			if stream != nil {
				t.Fatal("failed download returned an open stream")
			}
		}
		if !body.closed || !errors.Is(err, readErr) || !errors.Is(err, closeErr) {
			t.Fatalf("%s: closed=%v err=%v", method, body.closed, err)
		}
	}
	body := &agentTestStream{Reader: strings.NewReader("artifact")}
	client.httpClient.Transport = flowTransport(func(r *http.Request) (*http.Response, error) { return &http.Response{StatusCode: 200, Body: body}, nil })
	file, err := client.DownloadRestoreArtifact(ctx, 3)
	if err != nil || body.closed {
		t.Fatalf("premature close: %v", err)
	}
	got, err := io.ReadAll(file)
	if err != nil || string(got) != "artifact" {
		t.Fatalf("download: %q %v", got, err)
	}
	if err := file.Close(); err != nil || !body.closed {
		t.Fatalf("caller failed to close stream: %v", err)
	}
}

func TestMasterClientMalformedMessages(t *testing.T) {
	client := NewMasterClient("https://master.invalid", "fixture", false)
	ctx := t.Context()
	requests := 0
	client.httpClient.Transport = flowTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		return flowReply(200, "not an object")
	})
	if err := client.SubmitCommandResult(ctx, 1, true, "", make(chan int)); err == nil || !strings.Contains(err.Error(), "marshal result") || requests != 0 {
		t.Fatalf("invalid result sent: %v", err)
	}
	if cmd, err := client.PollCommand(ctx); cmd != nil || err == nil || !strings.Contains(err.Error(), "decode data") || requests != 1 {
		t.Fatalf("bad poll response: %+v %v", cmd, err)
	}
	truncated := &agentTestStream{Reader: failedAgentRead{io.ErrUnexpectedEOF}}
	client.httpClient.Transport = flowTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: truncated}, nil
	})
	if resp, err := client.Heartbeat(ctx, HeartbeatRequest{}); resp != nil || !errors.Is(err, io.ErrUnexpectedEOF) || !truncated.closed {
		t.Fatalf("truncated heartbeat: %+v %v", resp, err)
	}
}
