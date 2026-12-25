package s3

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestRangeReaderReadsZipWithoutFullDownload(t *testing.T) {
	var payload bytes.Buffer
	zw := zip.NewWriter(&payload)
	big, err := zw.CreateHeader(&zip.FileHeader{Name: "large.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := big.Write(bytes.Repeat([]byte("a"), 3<<20)); err != nil {
		t.Fatal(err)
	}
	entry, err := zw.Create("docs/nested/readme.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	data := payload.Bytes()

	var mu sync.Mutex
	var requests int
	var served int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		rangeHeader := strings.TrimSpace(r.Header.Get("Range"))
		if rangeHeader == "" {
			t.Errorf("unexpected full GET without Range")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if got := r.Header.Get("If-Match"); got != "" && got != `"etag-1"` {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		spec := strings.TrimPrefix(rangeHeader, "bytes=")
		parts := strings.SplitN(spec, "-", 2)
		var start, end int64
		if strings.HasPrefix(spec, "-") {
			length, parseErr := strconv.ParseInt(strings.TrimPrefix(spec, "-"), 10, 64)
			if parseErr != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			start = int64(len(data)) - length
			if start < 0 {
				start = 0
			}
			end = int64(len(data)) - 1
		} else {
			var parseErr error
			start, parseErr = strconv.ParseInt(parts[0], 10, 64)
			if parseErr != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if len(parts) > 1 && parts[1] != "" {
				end, parseErr = strconv.ParseInt(parts[1], 10, 64)
				if parseErr != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
			} else {
				end = int64(len(data)) - 1
			}
		}
		if start < 0 || end >= int64(len(data)) || start > end {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		chunk := data[start : end+1]
		mu.Lock()
		requests++
		served += int64(len(chunk))
		mu.Unlock()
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
	reader, size, err := store.OpenReaderAt(context.Background(), "blob.zip")
	if err != nil {
		t.Fatalf("OpenReaderAt() error = %v", err)
	}
	if size != int64(len(data)) {
		t.Fatalf("size = %d, want %d", size, len(data))
	}
	zr, err := zip.NewReader(reader, size)
	if err != nil {
		t.Fatalf("zip.NewReader() error = %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("zip entries = %d", len(zr.File))
	}

	// Reading a slice of the large entry's body via ReadAt should use a bounded
	// range request rather than downloading the archive.
	buf := make([]byte, 16)
	if _, err := reader.ReadAt(buf, 1024); err != nil && err != io.EOF {
		t.Fatalf("ReadAt() error = %v", err)
	}
	if !bytes.Equal(buf, bytes.Repeat([]byte("a"), 16)) {
		t.Fatalf("ReadAt() returned unexpected bytes")
	}

	mu.Lock()
	defer mu.Unlock()
	if requests == 0 {
		t.Fatal("no range requests made")
	}
	if served >= int64(len(data))/2 {
		t.Fatalf("served %d bytes of %d byte archive; expected only small ranges", served, len(data))
	}
}
