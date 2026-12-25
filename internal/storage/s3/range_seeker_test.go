package s3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestRangeSeekerSkipsBodiesWithoutExtraRequests(t *testing.T) {
	data := make([]byte, 512+2<<20+512)
	copy(data[:16], []byte("HEADER-START-123"))
	copy(data[len(data)-16:], []byte("TRAILER-END-456!"))
	bodyStart := int64(512)
	bodyEnd := int64(len(data) - 512)

	var mu sync.Mutex
	var requests []readRange
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Range") == "" {
			t.Errorf("unexpected request without range: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		start, end, ok := parseTestRange(r.Header.Get("Range"), int64(len(data)))
		if !ok {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		mu.Lock()
		requests = append(requests, readRange{start: start, end: end + 1})
		mu.Unlock()
		chunk := data[start : end+1]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("ETag", `"etag-1"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(chunk)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(chunk)
	}))
	defer srv.Close()

	cfg := aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("key", "secret", ""),
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(srv.URL)
		o.UsePathStyle = true
	})
	store := &S3Storage{client: client, bucket: "bucket"}

	reader, size, err := store.OpenReadSeeker(context.Background(), "object.bin", storage.RangeReadOptions{MaxFetchedBytes: 1 << 20})
	if err != nil {
		t.Fatalf("OpenReadSeeker() error = %v", err)
	}
	if size != int64(len(data)) {
		t.Fatalf("size = %d, want %d", size, len(data))
	}
	header := make([]byte, 16)
	if _, err := io.ReadFull(reader, header); err != nil {
		t.Fatalf("Read header error = %v", err)
	}
	if string(header) != "HEADER-START-123" {
		t.Fatalf("header = %q", header)
	}

	mu.Lock()
	beforeSeek := len(requests)
	mu.Unlock()
	if _, err := reader.Seek(int64(len(data)-16), io.SeekStart); err != nil {
		t.Fatalf("Seek() error = %v", err)
	}
	mu.Lock()
	afterSeek := len(requests)
	mu.Unlock()
	if afterSeek != beforeSeek {
		t.Fatalf("Seek issued %d request(s)", afterSeek-beforeSeek)
	}
	trailer := make([]byte, 16)
	if _, err := io.ReadFull(reader, trailer); err != nil {
		t.Fatalf("Read trailer error = %v", err)
	}
	if string(trailer) != "TRAILER-END-456!" {
		t.Fatalf("trailer = %q", trailer)
	}

	mu.Lock()
	defer mu.Unlock()
	var served int64
	for _, item := range requests {
		served += item.end - item.start
		if item.start < bodyEnd && bodyStart < item.end {
			t.Fatalf("request [%d,%d) touched the file body [%d,%d)", item.start, item.end, bodyStart, bodyEnd)
		}
	}
	if served > 4096 {
		t.Fatalf("served %d bytes; expected metadata-only ranges", served)
	}
}

func TestRangeSeekerEnforcesFetchedBudget(t *testing.T) {
	data := make([]byte, 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end, ok := parseTestRange(r.Header.Get("Range"), int64(len(data)))
		if !ok {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		chunk := data[start : end+1]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("ETag", `"etag-1"`)
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(chunk)
	}))
	defer srv.Close()

	cfg := aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("key", "secret", ""),
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(srv.URL)
		o.UsePathStyle = true
	})
	store := &S3Storage{client: client, bucket: "bucket"}
	reader, _, err := store.OpenReadSeeker(context.Background(), "object.bin", storage.RangeReadOptions{MaxFetchedBytes: 20})
	if err != nil {
		t.Fatalf("OpenReadSeeker() error = %v", err)
	}
	buf := make([]byte, 16)
	if _, err := io.ReadFull(reader, buf); err != nil {
		t.Fatalf("first read error = %v", err)
	}
	big := make([]byte, 100)
	if _, err := reader.Read(big); !errors.Is(err, storage.ErrRangeLimitExceeded) {
		t.Fatalf("second read error = %v, want ErrRangeLimitExceeded", err)
	}
}

type readRange struct {
	start int64
	end   int64
}

func parseTestRange(header string, size int64) (int64, int64, bool) {
	spec := strings.TrimPrefix(strings.TrimSpace(header), "bytes=")
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, 0, false
	}
	end, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || start < 0 || start >= size || end < start {
		return 0, 0, false
	}
	if end >= size {
		end = size - 1
	}
	return start, end, true
}
