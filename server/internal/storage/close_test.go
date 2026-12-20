package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type downloadOwner struct {
	fakeProvider
	openErr, stopErr error
	stops, closes    int
}

type ownedTestReader struct {
	io.Reader
	owner *downloadOwner
}

func (r *ownedTestReader) Close() error {
	r.owner.closes++
	return io.ErrClosedPipe
}

func (p *downloadOwner) Download(context.Context, string) (io.ReadCloser, error) {
	if p.openErr != nil {
		return nil, p.openErr
	}
	return &ownedTestReader{Reader: strings.NewReader("data"), owner: p}, nil
}

func (p *downloadOwner) Shutdown(ctx context.Context) error {
	p.stops++
	if p.openErr == nil && p.closes != 1 {
		return errors.New("shutdown before close")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return p.stopErr
}

func TestOpenDownloadOwnsProviderUntilStreamClose(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := &downloadOwner{stopErr: errors.New("private-marker")}
	reader, err := OpenDownload(ctx, p, "item")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil || string(data) != "data" || p.stops != 0 {
		t.Fatalf("reading: %v", err)
	}
	cancel()
	for i := 0; i < 2; i++ {
		err = reader.Close()
		if !errors.Is(err, io.ErrClosedPipe) || !errors.Is(err, p.stopErr) || strings.Contains(err.Error(), "private-marker") {
			t.Fatal("missing or unsafe close error")
		}
	}
	if p.stops != 1 || p.closes != 1 {
		t.Fatal("stream or client was closed more than once")
	}
}

func TestOpenDownloadReleasesOnOpenFailure(t *testing.T) {
	p := &downloadOwner{openErr: io.ErrUnexpectedEOF}
	if reader, err := OpenDownload(t.Context(), p, "item"); reader != nil || !errors.Is(err, p.openErr) || p.stops != 1 {
		t.Fatalf("failed opening: %v", err)
	}
}
