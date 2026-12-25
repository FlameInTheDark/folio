package archive

import (
	"context"
	"errors"
	"log/slog"

	"github.com/FlameInTheDark/folio/internal/storage"
)

var ErrRangeUnsupported = errors.New("storage does not support ranged reads")

type Service struct {
	storage storage.Storage
	limits  Limits
}

func NewService(store storage.Storage) *Service {
	return &Service{storage: store, limits: DefaultLimits()}
}

func (s *Service) SetLimits(limits Limits) {
	s.limits = limits.normalized()
}

// Structure reads and parses the archive structure directly from storage. Only
// the archive index/tail is fetched through ranged reads.
func (s *Service) Structure(ctx context.Context, storageKey string) (*Structure, error) {
	if s == nil || s.storage == nil {
		return nil, ErrUnsupported
	}
	opener, ok := s.storage.(storage.RandomAccessOpener)
	if !ok {
		return nil, ErrRangeUnsupported
	}
	reader, size, err := opener.OpenReaderAt(ctx, storageKey)
	if err != nil {
		return nil, err
	}
	structure, err := ParseZip(ctx, reader, size, s.limits)
	if err != nil {
		slog.Warn("unable to parse archive structure", slog.String("key", storageKey), slog.String("error", err.Error()))
		return nil, err
	}
	return structure, nil
}
