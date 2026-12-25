package storage

import (
	"context"
	"errors"
	"io"
)

type Storage interface {
	Put(ctx context.Context, object string, reader io.Reader) error
	Get(ctx context.Context, object string) ([]byte, error)
	OpenRange(ctx context.Context, object string, offset, length int64) (io.ReadCloser, error)
	Copy(ctx context.Context, from, to string) error
	Delete(ctx context.Context, object string) error
	ListObjects(ctx context.Context, prefix string) ([]ObjectItem, error)
	MoveObject(ctx context.Context, from, to string) error
	PresignPut(ctx context.Context, key, contentType, checksumBas64 string, size int64) (string, map[string][]string, error)
	PresignGet(ctx context.Context, key, mimeType string, inline bool) (string, error)
	Head(ctx context.Context, key string) (*ObjectMeta, error)
}

var ErrRangeLimitExceeded = errors.New("range read limit exceeded")

// RandomAccessOpener is implemented by storage backends that can read arbitrary
// byte ranges without downloading the entire object.
type RandomAccessOpener interface {
	OpenReaderAt(ctx context.Context, object string) (io.ReaderAt, int64, error)
}

type RangeReadOptions struct {
	// WindowBytes controls read-ahead. Zero means fetch exactly the bytes
	// requested by the caller.
	WindowBytes int64
	// MaxFetchedBytes limits bytes fetched from storage. Zero means no limit.
	MaxFetchedBytes int64
}

// RangeReadSeekerOpener opens a seekable reader backed by ranged reads. Seeking
// itself never performs I/O.
type RangeReadSeekerOpener interface {
	OpenReadSeeker(ctx context.Context, object string, opts RangeReadOptions) (io.ReadSeeker, int64, error)
}
