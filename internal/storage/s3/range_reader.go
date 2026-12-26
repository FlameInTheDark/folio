package s3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	rangeTailSize  = 128 << 10
	rangeChunkSize = 1 << 20
)

type rangeReaderAt struct {
	ctx     context.Context
	storage *S3Storage
	key     string
	size    int64
	etag    *string

	mu     sync.Mutex
	buf    []byte
	bufOff int64
}

// OpenReaderAt opens a cached ranged reader over an object. The first request
// reads only the tail so ZIP central directories can be parsed without
// downloading the entire object.
func (s *S3Storage) OpenReaderAt(ctx context.Context, object string) (io.ReaderAt, int64, error) {
	reader := &rangeReaderAt{ctx: ctx, storage: s, key: object}
	data, out, err := reader.get(fmt.Sprintf("bytes=-%d", rangeTailSize), rangeTailSize)
	if err != nil {
		return nil, 0, err
	}
	size, ok := parseContentRangeTotal(aws.ToString(out.ContentRange))
	if !ok {
		// Some S3-compatible servers return 200 for very small objects and omit
		// Content-Range. Use HEAD to get the authoritative size.
		meta, headErr := s.Head(ctx, object)
		if headErr != nil {
			return nil, 0, headErr
		}
		size = meta.Size
		if int64(len(data)) < size {
			return nil, 0, fmt.Errorf("range request did not return object contents")
		}
	}
	if size < 0 {
		return nil, 0, errors.New("object has invalid size")
	}
	if int64(len(data)) > size {
		data = data[:size]
	}
	reader.size = size
	reader.etag = out.ETag
	reader.buf = data
	reader.bufOff = size - int64(len(data))
	return reader, size, nil
}

func parseContentRangeTotal(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	idx := strings.LastIndexByte(value, '/')
	if idx < 0 || idx == len(value)-1 {
		return 0, false
	}
	total, err := strconv.ParseInt(strings.TrimSpace(value[idx+1:]), 10, 64)
	if err != nil || total < 0 {
		return 0, false
	}
	return total, true
}

func (r *rangeReaderAt) get(rangeHeader string, maxBytes int64) ([]byte, *s3.GetObjectOutput, error) {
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
	if maxBytes <= 0 {
		maxBytes = rangeChunkSize
	}
	data, err := io.ReadAll(io.LimitReader(out.Body, maxBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("unable to read object range: %w", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, nil, errors.New("range response exceeded requested size")
	}
	return data, out, nil
}

func (r *rangeReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative read offset")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if off >= r.size {
		return 0, io.EOF
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	end := min(off+int64(len(p)), r.size)
	if off < r.bufOff || end > r.bufOff+int64(len(r.buf)) {
		readLength := max(int64(len(p)), int64(rangeChunkSize))
		readEnd := min(off+readLength, r.size)
		data, _, err := r.get(fmt.Sprintf("bytes=%d-%d", off, readEnd-1), readEnd-off)
		if err != nil {
			return 0, err
		}
		r.buf = data
		r.bufOff = off
	}

	n := copy(p, r.buf[off-r.bufOff:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
