package http

import (
	"errors"
	"io"
	"mime"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/gin-gonic/gin"
)

type streamFixture struct {
	io.Reader
	closed   int
	closeErr error
}

func (s *streamFixture) Close() error {
	s.closed++
	return s.closeErr
}

func TestStreamArtifact(t *testing.T) {
	for _, size := range []int64{3, -1} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		r := &streamFixture{Reader: strings.NewReader("tar")}
		streamArtifact(c, r, size, "备份 #1.tar")
		headers := rec.Header()
		kind, params, err := mime.ParseMediaType(headers.Get("Content-Disposition"))
		if err != nil || kind != "attachment" || params["filename"] != "备份 #1.tar" || headers.Get("Cache-Control") != "private, no-store" || headers.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("unexpected headers: %v (%v)", headers, err)
		}
		if (size > 0 && headers.Get("Content-Length") != "3") || (size < 0 && headers.Get("Content-Length") != "") || r.closed != 1 || len(c.Errors) != 0 || rec.Body.String() != "tar" {
			t.Fatalf("size=%d headers=%v closed=%d errors=%v body=%q", size, headers, r.closed, c.Errors, rec.Body.String())
		}
	}
}

func TestStreamArtifactFailures(t *testing.T) {
	failure := errors.New("private-remote-name")
	for _, src := range []io.Reader{strings.NewReader("abc"), io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(failure))} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		reader := &streamFixture{Reader: src, closeErr: failure}
		streamArtifact(c, reader, 6, "")
		if reader.closed != 1 || len(c.Errors) != 2 || strings.Contains(c.Errors.String(), failure.Error()) || rec.Body.String() != "abc" || rec.Header().Get("Content-Length") != "6" {
			t.Fatalf("partial response: closed=%d errors=%v body=%q", reader.closed, c.Errors, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	reader := &streamFixture{Reader: iotest.ErrReader(failure)}
	streamArtifact(c, reader, 8, "bad.tar")
	if rec.Code != 500 || reader.closed != 1 || rec.Header().Get("Content-Length") != "" || rec.Header().Get("Content-Disposition") != "" || !strings.Contains(rec.Body.String(), "ARTIFACT_STREAM_FAILED") || strings.Contains(rec.Body.String(), failure.Error()) {
		t.Fatalf("expected clean error before streaming, got %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
}
