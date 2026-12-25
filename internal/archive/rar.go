package archive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/nwaples/rardecode/v2"
)

func ParseRAR(ctx context.Context, reader io.ReadSeeker, size int64, limits Limits) (*Structure, error) {
	if reader == nil || size < 0 {
		return nil, ErrInvalid
	}
	if size == 0 {
		return nil, ErrEmpty
	}
	limits = limits.normalized()
	rdr, err := rardecode.NewReader(reader, rardecode.BufferSize(512))
	if err != nil {
		return nil, mapRARError(ctx, err)
	}
	builder := newTreeBuilder(limits)
	for {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if builder.full() {
			builder.truncated = true
			break
		}
		header, nextErr := rdr.Next()
		if nextErr != nil {
			if errors.Is(nextErr, io.EOF) {
				break
			}
			return nil, mapRARError(ctx, nextErr)
		}
		kind := "file"
		sizeBytes := header.UnPackedSize
		if header.IsDir {
			kind = "folder"
			sizeBytes = 0
		} else if header.UnKnownSize || sizeBytes < 0 {
			sizeBytes = 0
		}
		builder.add(header.Name, kind, sizeBytes)
		if builder.stopped {
			break
		}
	}
	return builder.build(string(FormatRAR))
}

func mapRARError(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case ctx != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()):
		return ctx.Err()
	case errors.Is(err, storage.ErrRangeLimitExceeded):
		return ErrLimitExceeded
	case errors.Is(err, rardecode.ErrArchiveEncrypted):
		return fmt.Errorf("%w: %v", ErrEncrypted, err)
	case errors.Is(err, rardecode.ErrMultiVolume):
		return fmt.Errorf("%w: %v", ErrMultiVolume, err)
	case errors.Is(err, rardecode.ErrUnknownVersion):
		return fmt.Errorf("%w: %v", ErrUnsupported, err)
	case errors.Is(err, rardecode.ErrNoSig),
		errors.Is(err, rardecode.ErrCorruptBlockHeader),
		errors.Is(err, rardecode.ErrCorruptFileHeader),
		errors.Is(err, rardecode.ErrBadHeaderCRC),
		errors.Is(err, rardecode.ErrUnexpectedArcEnd),
		errors.Is(err, rardecode.ErrInvalidFileBlock),
		errors.Is(err, rardecode.ErrBadVolumeNumber),
		errors.Is(err, rardecode.ErrNoArchiveBlock):
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	case errors.Is(err, os.ErrInvalid):
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	default:
		return fmt.Errorf("unable to read rar archive: %w", err)
	}
}
