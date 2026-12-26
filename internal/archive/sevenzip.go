package archive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/FlameInTheDark/folio/internal/storage"
	"recursiveai.org/go/onearchive/sevenzip"
)

func Parse7z(ctx context.Context, reader io.ReaderAt, size int64, limits Limits) (*Structure, error) {
	if reader == nil || size < 0 {
		return nil, ErrInvalid
	}
	if size == 0 {
		return nil, ErrEmpty
	}
	limits = limits.normalized()
	libMaxEntries := int64(limits.MaxEntries) * 2
	if libMaxEntries < int64(limits.MaxEntries)+1000 {
		libMaxEntries = int64(limits.MaxEntries) + 1000
	}
	budgeted := &budgetReaderAt{reader: reader, limit: limits.MaxMetadataBytes}
	zr, err := sevenzip.NewReaderContext(
		ctx,
		budgeted,
		size,
		sevenzip.WithMaxHeaderSize(limits.MaxHeaderBytes),
		sevenzip.WithLimits(sevenzip.Limits{
			MaxEntries:    libMaxEntries,
			MaxNameLength: limits.MaxNameBytes,
			MaxNameDepth:  128,
			MaxTotalSize:  sevenzip.Unlimited,
			MaxWindowSize: 64 << 20,
			MaxMemory:     64 << 20,
		}),
	)
	if err != nil {
		if budgeted.exceeded {
			return nil, ErrLimitExceeded
		}
		return nil, map7zError(ctx, err)
	}
	defer func() { _ = zr.Close() }()

	builder := newTreeBuilder(limits)
	for entry, iterErr := range zr.Entries() {
		if iterErr != nil {
			if budgeted.exceeded {
				return nil, ErrLimitExceeded
			}
			return nil, map7zError(ctx, iterErr)
		}
		if entry == nil || entry.Anti {
			continue
		}
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if builder.full() {
			builder.truncated = true
			break
		}
		kind := "file"
		sizeBytes := entry.Size
		if entry.Type == sevenzip.TypeDir || strings.HasSuffix(entry.Name, "/") {
			kind = "folder"
			sizeBytes = 0
		} else if entry.Type != sevenzip.TypeFile {
			sizeBytes = 0
		}
		if sizeBytes < 0 {
			sizeBytes = 0
		}
		builder.add(entry.Name, kind, sizeBytes)
		if builder.stopped {
			break
		}
	}
	if budgeted.exceeded {
		return nil, ErrLimitExceeded
	}
	return builder.build(string(Format7z))
}

func map7zError(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case ctx != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()):
		return ctx.Err()
	case errors.Is(err, storage.ErrRangeLimitExceeded), errors.Is(err, sevenzip.ErrLimit):
		return fmt.Errorf("%w: %v", ErrLimitExceeded, err)
	case errors.Is(err, sevenzip.ErrPassword):
		return fmt.Errorf("%w: %v", ErrEncrypted, err)
	case errors.Is(err, sevenzip.ErrUnsupported):
		return fmt.Errorf("%w: %v", ErrUnsupported, err)
	case errors.Is(err, sevenzip.ErrFormat), errors.Is(err, sevenzip.ErrChecksum):
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	default:
		return fmt.Errorf("unable to read 7z archive: %w", err)
	}
}
