package s3

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type rangeSeeker struct {
	ctx     context.Context
	storage *S3Storage
	key     string
	size    int64
	etag    *string

	window     int64
	maxFetched int64
	fetched    int64

	pos    int64
	buf    []byte
	bufOff int64
}

// OpenReadSeeker opens a small-window ranged reader for sequential formats.
// Seeking never issues a request, which lets parsers skip file bodies.
func (s *S3Storage) OpenReadSeeker(ctx context.Context, object string, opts storage.RangeReadOptions) (io.ReadSeeker, int64, error) {
	reader := &rangeSeeker{
		ctx:        ctx,
		storage:    s,
		key:        object,
		window:     opts.WindowBytes,
		maxFetched: opts.MaxFetchedBytes,
	}
	if reader.window < 0 {
		reader.window = 0
	}
	if err := reader.init(); err != nil {
		return nil, 0, err
	}
	return reader, reader.size, nil
}

func (r *rangeSeeker) init() error {
	data, out, err := r.fetchRaw("bytes=0-0", 1)
	if err != nil {
		// Empty objects reject a one-byte range with 416. Fall back to HEAD
		// only to establish that the object exists and has zero length.
		if meta, headErr := r.storage.Head(r.ctx, r.key); headErr == nil && meta.Size == 0 {
			r.size = 0
			return nil
		}
		return err
	}
	size, ok := parseContentRangeTotal(aws.ToString(out.ContentRange))
	if !ok {
		meta, headErr := r.storage.Head(r.ctx, r.key)
		if headErr != nil {
			return headErr
		}
		size = meta.Size
		if int64(len(data)) > size {
			data = data[:size]
		}
	}
	if size < 0 {
		return errors.New("object has invalid size")
	}
	if int64(len(data)) > size {
		data = data[:size]
	}
	r.size = size
	r.etag = out.ETag
	_ = data
	return nil
}

func (r *rangeSeeker) fetchRaw(rangeHeader string, maxBytes int64) ([]byte, *s3.GetObjectOutput, error) {
	if r.ctx != nil {
		if err := r.ctx.Err(); err != nil {
			return nil, nil, err
		}
	}
	if maxBytes <= 0 {
		return nil, nil, errors.New("invalid range length")
	}
	if r.maxFetched > 0 && r.fetched+maxBytes > r.maxFetched {
		return nil, nil, storage.ErrRangeLimitExceeded
	}
	input := &s3.GetObjectInput{
		Bucket: aws.String(r.storage.bucket),
		Key:    aws.String(r.key),
		Range:  aws.String(rangeHeader),
	}
	if r.etag != nil {
		input.IfMatch = r.etag
	}
	out, err := r.storage.client.GetObject(r.ctx, input)
	if err != nil {
		return nil, nil, fmt.Errorf("unable to read object range: %w", err)
	}
	defer func() { _ = out.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(out.Body, maxBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("unable to read object range: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, nil, errors.New("range response exceeded requested size")
	}
	if r.maxFetched > 0 && r.fetched+int64(len(data)) > r.maxFetched {
		return nil, nil, storage.ErrRangeLimitExceeded
	}
	r.fetched += int64(len(data))
	return data, out, nil
}

func (r *rangeSeeker) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.ctx != nil {
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
	}
	if r.pos < 0 || r.pos >= r.size {
		return 0, io.EOF
	}
	end := min(r.pos+int64(len(p)), r.size)
	if r.pos < r.bufOff || end > r.bufOff+int64(len(r.buf)) {
		readLength := int64(len(p))
		if r.window > readLength {
			readLength = r.window
		}
		if readLength > r.size-r.pos {
			readLength = r.size - r.pos
		}
		if r.maxFetched > 0 && r.fetched+readLength > r.maxFetched {
			return 0, storage.ErrRangeLimitExceeded
		}
		data, _, err := r.fetchRaw(fmt.Sprintf("bytes=%d-%d", r.pos, r.pos+readLength-1), readLength)
		if err != nil {
			return 0, err
		}
		r.buf = data
		r.bufOff = r.pos
	}
	n := copy(p, r.buf[r.pos-r.bufOff:])
	r.pos += int64(n)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (r *rangeSeeker) Seek(offset int64, whence int) (int64, error) {
	var target int64
	switch whence {
	case io.SeekStart:
		target = offset
	case io.SeekCurrent:
		target = r.pos + offset
	case io.SeekEnd:
		target = r.size + offset
	default:
		return 0, errors.New("invalid seek whence")
	}
	if target < 0 || target > r.size {
		return 0, fmt.Errorf("seek offset %d out of range", target)
	}
	r.pos = target
	return r.pos, nil
}
