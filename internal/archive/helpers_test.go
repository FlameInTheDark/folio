package archive

import (
	"bytes"
	"io"
)

type readRange struct {
	start int64
	end   int64
}

type trackingReadSeeker struct {
	r     *bytes.Reader
	pos   int64
	reads []readRange
}

func newTrackingReadSeeker(data []byte) *trackingReadSeeker {
	return &trackingReadSeeker{r: bytes.NewReader(data)}
}

func (t *trackingReadSeeker) Read(p []byte) (int, error) {
	start := t.pos
	n, err := t.r.Read(p)
	if n > 0 {
		t.reads = append(t.reads, readRange{start: start, end: start + int64(n)})
		t.pos += int64(n)
	}
	return n, err
}

func (t *trackingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	pos, err := t.r.Seek(offset, whence)
	if err == nil {
		t.pos = pos
	}
	return pos, err
}

func (t *trackingReadSeeker) totalRead() int64 {
	var total int64
	for _, item := range t.reads {
		total += item.end - item.start
	}
	return total
}

func (t *trackingReadSeeker) overlaps(start, end int64) bool {
	for _, item := range t.reads {
		if item.start < end && start < item.end {
			return true
		}
	}
	return false
}

type trackingReaderAt struct {
	r     *bytes.Reader
	reads []readRange
	total int64
}

func newTrackingReaderAt(data []byte) *trackingReaderAt {
	return &trackingReaderAt{r: bytes.NewReader(data)}
}

func (t *trackingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := t.r.ReadAt(p, off)
	if n > 0 {
		t.reads = append(t.reads, readRange{start: off, end: off + int64(n)})
		t.total += int64(n)
	}
	return n, err
}

var _ io.ReadSeeker = (*trackingReadSeeker)(nil)
var _ io.ReaderAt = (*trackingReaderAt)(nil)
