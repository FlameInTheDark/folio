package archive

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/cache/cachetest"
	"github.com/FlameInTheDark/folio/internal/storage"
)

type countingArchiveStorage struct {
	rangeOnlyStorage
	openReaderAtCalls   int
	openReadSeekerCalls int
}

func (s *countingArchiveStorage) OpenReaderAt(ctx context.Context, object string) (io.ReaderAt, int64, error) {
	s.openReaderAtCalls++
	return s.rangeOnlyStorage.OpenReaderAt(ctx, object)
}

func (s *countingArchiveStorage) OpenReadSeeker(ctx context.Context, object string, opts storage.RangeReadOptions) (io.ReadSeeker, int64, error) {
	s.openReadSeekerCalls++
	return s.rangeOnlyStorage.OpenReadSeeker(ctx, object, opts)
}

func TestStructureCachesParsedResultByKeyAndLimits(t *testing.T) {
	data := makeZip(t, map[string]string{"docs/a.txt": "a"})
	store := &countingArchiveStorage{rangeOnlyStorage: rangeOnlyStorage{data: data}}
	service := NewService(store)
	service.SetCache(cache.NewWithClient(cachetest.NewMemory()))
	ctx := context.Background()

	first, err := service.Structure(ctx, "blobs/key.zip", "ZIP")
	if err != nil {
		t.Fatalf("first Structure() error = %v", err)
	}
	second, err := service.Structure(ctx, "blobs/key.zip", "zip")
	if err != nil {
		t.Fatalf("second Structure() error = %v", err)
	}
	if store.openReaderAtCalls != 1 {
		t.Fatalf("OpenReaderAt calls = %d, want 1", store.openReaderAtCalls)
	}
	if first.FileCount != second.FileCount || first.FolderCount != second.FolderCount {
		t.Fatalf("cached structure differs: %+v vs %+v", first, second)
	}

	// Changing limits must use a separate cache entry.
	service.SetLimits(Limits{MaxEntries: 1})
	if _, err := service.Structure(ctx, "blobs/key.zip", "zip"); err != nil {
		t.Fatalf("Structure() with limits error = %v", err)
	}
	if store.openReaderAtCalls != 2 {
		t.Fatalf("OpenReaderAt calls after limit change = %d, want 2", store.openReaderAtCalls)
	}
}

func TestStructureErrorsAndUnavailableService(t *testing.T) {
	ctx := context.Background()
	if _, err := (*Service)(nil).Structure(ctx, "key", "zip"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("nil service error = %v, want ErrUnsupported", err)
	}
	service := NewService(nil)
	if _, err := service.Structure(ctx, "key", "zip"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("nil storage error = %v, want ErrUnsupported", err)
	}
	service = NewService(&rangeOnlyStorage{data: []byte("x")})
	if _, err := service.Structure(ctx, "key", ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("empty format error = %v, want ErrUnsupported", err)
	}
	if _, err := service.Structure(ctx, "key", "zip"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid archive error = %v, want ErrInvalid", err)
	}
}

func TestIsSupportedArchive(t *testing.T) {
	supported := []struct {
		name string
		mime string
	}{
		{"bundle.zip", ""},
		{"bundle.tar", ""},
		{"bundle.7z", ""},
		{"bundle.rar", ""},
		{"bundle.bin", "application/zip"},
		{"bundle.bin", "application/x-tar"},
	}
	for _, tc := range supported {
		if !IsSupportedArchive(tc.name, tc.mime) {
			t.Fatalf("IsSupportedArchive(%q, %q) = false, want true", tc.name, tc.mime)
		}
	}
	for _, tc := range []struct{ name, mime string }{
		{"notes.txt", "text/plain"},
		{"bundle.tar.gz", "application/gzip"},
		{"bundle.bin", "application/octet-stream"},
	} {
		if IsSupportedArchive(tc.name, tc.mime) {
			t.Fatalf("IsSupportedArchive(%q, %q) = true, want false", tc.name, tc.mime)
		}
	}
}

func TestNormalizeArchiveError(t *testing.T) {
	other := errors.New("boom")
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"nil", nil, nil},
		{"limit", ErrLimitExceeded, ErrLimitExceeded},
		{"range limit", storage.ErrRangeLimitExceeded, ErrLimitExceeded},
		{"canceled", context.Canceled, context.Canceled},
		{"deadline", context.DeadlineExceeded, context.DeadlineExceeded},
		{"other", other, other},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeArchiveError(context.Background(), tc.err)
			if !errors.Is(got, tc.want) && got != tc.want {
				t.Fatalf("normalizeArchiveError() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReadSeekerAt(t *testing.T) {
	r := newReadSeekerAt(bytes.NewReader([]byte("abcdef")), 6)
	if _, err := r.ReadAt(make([]byte, 2), -1); err == nil {
		t.Fatal("negative offset should fail")
	}
	if n, err := r.ReadAt(nil, 0); n != 0 || err != nil {
		t.Fatalf("empty read = %d, %v", n, err)
	}
	if n, err := r.ReadAt(make([]byte, 2), 6); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("read at EOF = %d, %v", n, err)
	}
	buf := make([]byte, 4)
	if n, err := r.ReadAt(buf, 1); n != 4 || err != nil || string(buf) != "bcde" {
		t.Fatalf("middle read = %d, %v, %q", n, err, buf)
	}
	if n, err := r.ReadAt(buf, 4); n != 2 || !errors.Is(err, io.EOF) || string(buf[:n]) != "ef" {
		t.Fatalf("partial read = %d, %v, %q", n, err, buf[:n])
	}
}
