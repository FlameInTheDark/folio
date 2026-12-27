package metadata

import (
	"context"
	"errors"

	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
)

func (e *Extractor) buildArchiveInfo(ctx context.Context, name, mimeType, storageKey string, sizeBytes int64) (*ArchiveInfo, error) {
	format := archivepkg.DetectFormat(name, mimeType)
	info := &ArchiveInfo{}
	if format == "" {
		info.Format = extensionOf(name)
		info.Error = "archive summary is not available for this format"
		return info, nil
	}
	info.Format = format
	if e.archives == nil {
		info.Error = "archive summary is unavailable"
		return info, nil
	}
	structure, err := e.archives.Structure(ctx, storageKey, format)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch {
		case errors.Is(err, archivepkg.ErrEmpty):
			return info, nil
		case errors.Is(err, archivepkg.ErrEncrypted):
			info.Error = "archive headers are encrypted"
		case errors.Is(err, archivepkg.ErrMultiVolume):
			info.Error = "multi-volume archives are not supported"
		case errors.Is(err, archivepkg.ErrLimitExceeded):
			info.Error = "archive scan limit exceeded"
		case errors.Is(err, archivepkg.ErrUnsupported), errors.Is(err, archivepkg.ErrRangeUnsupported):
			info.Error = "archive summary is not available for this format"
		case errors.Is(err, archivepkg.ErrInvalid):
			info.Error = "archive is invalid or could not be read"
		case errors.Is(err, context.DeadlineExceeded):
			info.Error = "archive scan timed out"
		default:
			info.Error = "archive summary is unavailable"
		}
		return info, nil
	}
	info.FileCount = structure.FileCount
	info.FolderCount = structure.FolderCount
	info.UncompressedBytes = structure.TotalBytes
	info.CompressedBytes = sizeBytes
	info.Truncated = structure.Truncated
	if info.UncompressedBytes > 0 && sizeBytes > 0 {
		info.CompressionRatio = round4(float64(sizeBytes) / float64(info.UncompressedBytes))
	}
	return info, nil
}
