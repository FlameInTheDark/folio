package drive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
)

// ETag returns the strong ETag body (without quotes) for a node.
func ETag(n nodes.Node) string {
	if n.Kind == nodes.NodeKindFile && n.CurrentVersionID != nil {
		return "v" + strconv.FormatInt(*n.CurrentVersionID, 10)
	}
	return fmt.Sprintf("f%d-%d", n.ID, n.ModifiedAt.Time.UTC().UnixNano())
}

func IsDir(n nodes.Node) bool {
	return n.Kind != nodes.NodeKindFile
}

func NodeSize(n nodes.Node) int64 {
	if n.SizeBytes != nil {
		return *n.SizeBytes
	}
	return 0
}

func NodeMime(n nodes.Node) string {
	if n.MimeType != nil && *n.MimeType != "" {
		return *n.MimeType
	}
	if n.Kind == nodes.NodeKindFile {
		return "application/octet-stream"
	}
	return ""
}

// OpenNode returns a range-capable reader for a file node.
func (s *Service) OpenNode(ctx context.Context, n nodes.Node) (io.ReadSeekCloser, error) {
	if n.Kind != nodes.NodeKindFile {
		return nil, httpError(http.StatusMethodNotAllowed, "not a file")
	}
	blob, err := s.files.GetNodeBlob(ctx, n.ID)
	if err != nil {
		return nil, httpError(http.StatusNotFound, "file not found")
	}
	return &rangeReader{
		ctx:     ctx,
		storage: s.storage,
		key:     blob.S3Key,
		size:    blob.SizeBytes,
	}, nil
}

type rangeReader struct {
	ctx     context.Context
	storage interface {
		OpenRange(ctx context.Context, object string, offset, length int64) (io.ReadCloser, error)
	}
	key    string
	size   int64
	pos    int64
	stream io.ReadCloser
}

func (r *rangeReader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	if r.stream == nil {
		stream, err := r.storage.OpenRange(r.ctx, r.key, r.pos, r.size-r.pos)
		if err != nil {
			return 0, err
		}
		r.stream = stream
	}
	n, err := r.stream.Read(p)
	r.pos += int64(n)
	if errors.Is(err, io.EOF) && r.pos < r.size {
		_ = r.stream.Close()
		r.stream = nil
		return n, nil
	}
	if err != nil {
		_ = r.stream.Close()
		r.stream = nil
	}
	return n, err
}

func (r *rangeReader) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = r.size + offset
	default:
		return 0, errors.New("invalid seek whence")
	}
	if next < 0 {
		return 0, errors.New("negative seek position")
	}
	if next != r.pos && r.stream != nil {
		_ = r.stream.Close()
		r.stream = nil
	}
	r.pos = next
	return next, nil
}

func (r *rangeReader) Close() error {
	if r.stream != nil {
		err := r.stream.Close()
		r.stream = nil
		return err
	}
	return nil
}
