package archive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/storage"
)

var ErrRangeUnsupported = errors.New("storage does not support ranged reads")

const (
	defaultParseTimeout = 45 * time.Second
	archiveStructureTTL = 6 * time.Hour
)

type Service struct {
	storage storage.Storage
	limits  Limits
	cache   *cache.Cache
}

func NewService(store storage.Storage) *Service {
	return &Service{storage: store, limits: DefaultLimits()}
}

func (s *Service) SetLimits(limits Limits) {
	s.limits = limits.normalized()
}

func (s *Service) SetCache(c *cache.Cache) {
	if s != nil {
		s.cache = c
	}
}

// Structure reads and parses the archive structure directly from storage. Only
// archive metadata is fetched through ranged reads; archive file contents are
// never downloaded or extracted.
func (s *Service) Structure(ctx context.Context, storageKey, format string) (*Structure, error) {
	if s == nil || s.storage == nil {
		return nil, ErrUnsupported
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		return nil, ErrUnsupported
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultParseTimeout)
		defer cancel()
	}
	limits := s.limits.normalized()
	if s.cache != nil {
		key := fmt.Sprintf("archive:structure:%s:%s:%d:%d:%d:%d", storageKey, format, limits.MaxEntries, limits.MaxNameBytes, limits.MaxMetadataBytes, limits.MaxHeaderBytes)
		structure, err := cache.GetOrLoad(ctx, s.cache, key, archiveStructureTTL, func(ctx context.Context) (Structure, error) {
			parsed, err := s.parseStructure(ctx, storageKey, format, limits)
			if err != nil {
				return Structure{}, err
			}
			return *parsed, nil
		})
		if err != nil {
			return nil, err
		}
		return &structure, nil
	}
	return s.parseStructure(ctx, storageKey, format, limits)
}

func (s *Service) parseStructure(ctx context.Context, storageKey, format string, limits Limits) (*Structure, error) {
	var (
		structure *Structure
		err       error
	)
	switch Format(format) {
	case FormatZip:
		var opener storage.RandomAccessOpener
		opener, err = randomAccessOpener(s.storage)
		if err != nil {
			return nil, err
		}
		var reader io.ReaderAt
		var size int64
		reader, size, err = opener.OpenReaderAt(ctx, storageKey)
		if err == nil {
			structure, err = ParseZip(ctx, reader, size, limits)
		}
	case Format7z:
		var opener storage.RangeReadSeekerOpener
		opener, err = readSeekerOpener(s.storage)
		if err != nil {
			return nil, err
		}
		var reader io.ReadSeeker
		var size int64
		reader, size, err = opener.OpenReadSeeker(ctx, storageKey, storage.RangeReadOptions{
			MaxFetchedBytes: limits.MaxMetadataBytes,
		})
		if err == nil {
			structure, err = Parse7z(ctx, newReadSeekerAt(reader, size), size, limits)
		}
	case FormatTar:
		var opener storage.RangeReadSeekerOpener
		opener, err = readSeekerOpener(s.storage)
		if err != nil {
			return nil, err
		}
		var reader io.ReadSeeker
		var size int64
		reader, size, err = opener.OpenReadSeeker(ctx, storageKey, storage.RangeReadOptions{
			MaxFetchedBytes: limits.MaxMetadataBytes,
		})
		if err == nil {
			structure, err = ParseTar(ctx, reader, size, limits)
		}
	case FormatRAR:
		var opener storage.RangeReadSeekerOpener
		opener, err = readSeekerOpener(s.storage)
		if err != nil {
			return nil, err
		}
		var reader io.ReadSeeker
		var size int64
		reader, size, err = opener.OpenReadSeeker(ctx, storageKey, storage.RangeReadOptions{
			MaxFetchedBytes: limits.MaxMetadataBytes,
		})
		if err == nil {
			structure, err = ParseRAR(ctx, reader, size, limits)
		}
	default:
		return nil, ErrUnsupported
	}
	err = normalizeArchiveError(ctx, err)
	if err != nil {
		slog.Warn("unable to parse archive structure", slog.String("key", storageKey), slog.String("format", format), slog.String("error", err.Error()))
		return nil, err
	}
	return structure, nil
}

func randomAccessOpener(store storage.Storage) (storage.RandomAccessOpener, error) {
	opener, ok := store.(storage.RandomAccessOpener)
	if !ok {
		return nil, ErrRangeUnsupported
	}
	return opener, nil
}

func readSeekerOpener(store storage.Storage) (storage.RangeReadSeekerOpener, error) {
	opener, ok := store.(storage.RangeReadSeekerOpener)
	if !ok {
		return nil, ErrRangeUnsupported
	}
	return opener, nil
}

type readSeekerAt struct {
	mu     sync.Mutex
	reader io.ReadSeeker
	size   int64
}

func newReadSeekerAt(reader io.ReadSeeker, size int64) *readSeekerAt {
	return &readSeekerAt{reader: reader, size: size}
}

func (r *readSeekerAt) ReadAt(p []byte, off int64) (int, error) {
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
	if _, err := r.reader.Seek(off, io.SeekStart); err != nil {
		return 0, err
	}
	want := len(p)
	if remaining := r.size - off; int64(want) > remaining {
		want = int(remaining)
	}
	n, err := io.ReadFull(r.reader, p[:want])
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return n, io.EOF
		}
		return n, err
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func normalizeArchiveError(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrLimitExceeded):
		return err
	case errors.Is(err, storage.ErrRangeLimitExceeded):
		return ErrLimitExceeded
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case ctx != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()):
		return ctx.Err()
	default:
		return err
	}
}
