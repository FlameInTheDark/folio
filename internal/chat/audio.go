package chatservice

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/mediautil"
)

const (
	maxAudioSourceBytes     = 64 << 20
	maxAudioAttachmentBytes = 16 << 20
	maxAudioSeconds         = 300
	maxAudioFilesPerTurn    = 2
)

type audioAttachment struct {
	fileID   int64
	name     string
	mimeType string
	dataURL  string
}

func normalizeAudioMime(mimeType string) string {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if i := strings.IndexByte(mimeType, ';'); i >= 0 {
		mimeType = strings.TrimSpace(mimeType[:i])
	}
	return mimeType
}

func isAudioMime(mimeType string) bool {
	return strings.HasPrefix(normalizeAudioMime(mimeType), "audio/")
}

func transcodeAudioForChat(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("audio is empty")
	}
	wav, err := mediautil.TranscodeAudioWAV(ctx, data, maxAudioSeconds)
	if err != nil {
		return nil, err
	}
	if len(wav) <= 44 {
		return nil, errors.New("converted audio is empty")
	}
	if len(wav) > maxAudioAttachmentBytes {
		return nil, fmt.Errorf("audio is too long after conversion (%d bytes)", len(wav))
	}
	return wav, nil
}

func (s *Service) audioAttachmentForNode(ctx context.Context, node nodes.Node) (audioAttachment, error) {
	if s.blobs == nil {
		return audioAttachment{}, errors.New("object storage is unavailable")
	}
	blob, err := s.files.GetNodeBlob(ctx, node.ID)
	if err != nil {
		return audioAttachment{}, err
	}
	mimeType := normalizeAudioMime(blob.MimeType)
	if !strings.HasPrefix(mimeType, "audio/") {
		return audioAttachment{}, fmt.Errorf("unsupported audio type %q", blob.MimeType)
	}
	if blob.SizeBytes <= 0 || blob.SizeBytes > maxAudioSourceBytes {
		return audioAttachment{}, fmt.Errorf("audio is too large (%d bytes)", blob.SizeBytes)
	}
	data, err := s.blobs.Get(ctx, blob.S3Key)
	if err != nil {
		return audioAttachment{}, err
	}
	if len(data) == 0 {
		return audioAttachment{}, errors.New("audio is empty")
	}
	if len(data) > maxAudioSourceBytes {
		return audioAttachment{}, fmt.Errorf("audio is too large (%d bytes)", len(data))
	}
	wav, err := transcodeAudioForChat(ctx, data)
	if err != nil {
		return audioAttachment{}, err
	}
	return audioAttachment{
		fileID:   node.ID,
		name:     node.Name,
		mimeType: "audio/wav",
		dataURL:  "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav),
	}, nil
}
