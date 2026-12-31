package rclone

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/storage"

	"github.com/rclone/rclone/fs"
)

type fallbackStorageFS struct {
	fs.Fs
	item     *fallbackStorageObject
	failure  error
	features fs.Features
}

func (f *fallbackStorageFS) NewObject(context.Context, string) (fs.Object, error) {
	return f.item, f.failure
}
func (f *fallbackStorageFS) Features() *fs.Features              { return &f.features }
func (f *fallbackStorageFS) Mkdir(context.Context, string) error { return f.failure }
func (f *fallbackStorageFS) List(context.Context, string) (fs.DirEntries, error) {
	return nil, io.ErrUnexpectedEOF
}
func (f *fallbackStorageFS) Put(context.Context, io.Reader, fs.ObjectInfo, ...fs.OpenOption) (fs.Object, error) {
	return nil, io.ErrShortWrite
}

type fallbackStorageObject struct {
	fs.Object
	openErr, removeErr error
	opens, closes      int
}

func (o *fallbackStorageObject) Open(_ context.Context, opts ...fs.OpenOption) (io.ReadCloser, error) {
	if len(opts) > 0 {
		return nil, errors.New("no range support")
	}
	if o.openErr != nil {
		return nil, o.openErr
	}
	o.opens++
	return &storageBody{Reader: strings.NewReader("abcdef"), owner: o}, nil
}
func (o *fallbackStorageObject) Remove(context.Context) error { return o.removeErr }

type storageBody struct {
	io.Reader
	owner *fallbackStorageObject
}

func (b *storageBody) Close() error { b.owner.closes++; return nil }

func TestProviderRangeFallbackLimitsAndClosesBody(t *testing.T) {
	ctx := t.Context()
	obj := &fallbackStorageObject{}
	p := newProvider(storage.ProviderTypeRclone, &fallbackStorageFS{item: obj})
	for _, tc := range []struct {
		offset, length int64
		want           string
	}{
		{0, 1, "a"}, {2, 3, "cde"}, {5, 1, "f"},
	} {
		reader, err := p.DownloadRange(ctx, "file", tc.offset, tc.length)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(reader)
		if err = errors.Join(err, reader.Close()); err != nil || string(body) != tc.want {
			t.Fatalf("range %d/%d: %q %v", tc.offset, tc.length, body, err)
		}
	}
	if _, err := p.DownloadRange(ctx, "file", 8, 1); err == nil {
		t.Fatal("accepted offset beyond end")
	}
	if obj.opens != 4 || obj.closes != obj.opens {
		t.Fatalf("opened %d, closed %d", obj.opens, obj.closes)
	}
	for _, args := range [][2]int64{{-1, 2}, {0, 0}, {0, -1}} {
		if _, err := p.DownloadRange(ctx, "file", args[0], args[1]); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	if obj.opens != 4 {
		t.Fatal("invalid ranges opened the object")
	}
}

func TestProviderBackendErrorsAndIdempotentDeletion(t *testing.T) {
	ctx := t.Context()
	obj := &fallbackStorageObject{openErr: os.ErrPermission, removeErr: fs.ErrorObjectNotFound}
	backend := &fallbackStorageFS{item: obj}
	p := newProvider(storage.ProviderTypeRclone, backend)
	assertErr := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	_, err := p.Download(ctx, "item")
	assertErr(err, os.ErrPermission)
	_, err = p.DownloadRange(ctx, "item", 1, 2)
	assertErr(err, os.ErrPermission)
	assertErr(p.TestConnection(ctx), io.ErrUnexpectedEOF)
	assertErr(p.Upload(ctx, "item", strings.NewReader("X"), 1, nil), io.ErrShortWrite)
	assertErr(p.Delete(ctx, "item"), nil)
	obj.removeErr = os.ErrPermission
	assertErr(p.Delete(ctx, "item"), os.ErrPermission)
	backend.failure = fs.ErrorDirNotFound
	assertErr(p.Delete(ctx, "item"), nil)
	backend.failure = os.ErrPermission
	assertErr(p.TestConnection(ctx), os.ErrPermission)
	assertErr(p.Upload(ctx, "folder/item", strings.NewReader("X"), 1, nil), os.ErrPermission)
	assertErr(p.Delete(ctx, "item"), os.ErrPermission)
	_, err = p.Download(ctx, "item")
	assertErr(err, os.ErrPermission)
	_, err = p.DownloadRange(ctx, "item", 0, 1)
	assertErr(err, os.ErrPermission)
	_, err = p.About(ctx)
	assertErr(err, storage.ErrCapacityUnsupported)
	backend.features.About = func(context.Context) (*fs.Usage, error) { return nil, os.ErrPermission }
	_, err = p.About(ctx)
	assertErr(err, os.ErrPermission)
	backend.features.Shutdown = func(context.Context) error { return io.ErrClosedPipe }
	assertErr(p.Shutdown(ctx), io.ErrClosedPipe)
}

func TestProviderRemoveOnlyEmptyDirectories(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	for _, path := range []string{"backups/empty/nested", "backups/live", "unrelated"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "backups", "live", "item")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocalDiskFactory().New(ctx, map[string]any{"basePath": file}); err == nil {
		t.Fatal("accepted a file as a storage directory")
	}
	provider, err := NewLocalDiskFactory().New(ctx, map[string]any{"basePath": dir})
	if err != nil {
		t.Fatal(err)
	}
	defer storage.CloseProvider(ctx, provider)
	p := provider.(*Provider)
	if err := p.RemoveEmptyDirs(ctx, "backups"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups", "empty")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("empty tree not removed: %v", err)
	}
	for _, path := range []string{file, filepath.Join(dir, "unrelated")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("lost %q: %v", path, err)
		}
	}
}
