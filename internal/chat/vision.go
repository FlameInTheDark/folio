package chatservice

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/mediautil"
	"github.com/firebase/genkit/go/ai"
)

const (
	maxVisionImageBytes    = 16 << 20
	maxVisionImagesPerTurn = 4
)

type imageAttachment struct {
	fileID   int64
	name     string
	mimeType string
	dataURL  string
}

func normalizeImageMime(mimeType string) string {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if i := strings.IndexByte(mimeType, ';'); i >= 0 {
		mimeType = strings.TrimSpace(mimeType[:i])
	}
	if mimeType == "image/jpg" {
		return "image/jpeg"
	}
	return mimeType
}

func isImageMime(mimeType string) bool {
	return strings.HasPrefix(normalizeImageMime(mimeType), "image/")
}

func isSupportedVisionMime(mimeType string) bool {
	switch normalizeImageMime(mimeType) {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/bmp":
		return true
	default:
		return false
	}
}

func (s *Service) imageAttachmentForNode(ctx context.Context, node nodes.Node) (imageAttachment, error) {
	if s.blobs == nil {
		return imageAttachment{}, errors.New("object storage is unavailable")
	}
	blob, err := s.files.GetNodeBlob(ctx, node.ID)
	if err != nil {
		return imageAttachment{}, err
	}
	mimeType := normalizeImageMime(blob.MimeType)
	if !isSupportedVisionMime(mimeType) {
		return imageAttachment{}, fmt.Errorf("unsupported image type %q", blob.MimeType)
	}
	if blob.SizeBytes <= 0 || blob.SizeBytes > maxVisionImageBytes {
		return imageAttachment{}, fmt.Errorf("image is too large (%d bytes)", blob.SizeBytes)
	}
	data, err := s.blobs.Get(ctx, blob.S3Key)
	if err != nil {
		return imageAttachment{}, err
	}
	if len(data) == 0 {
		return imageAttachment{}, errors.New("image is empty")
	}
	prepared := mediautil.PrepareVisionImage(data, mimeType)
	data = prepared.Data
	mimeType = normalizeImageMime(prepared.MimeType)
	if len(data) > maxVisionImageBytes {
		return imageAttachment{}, fmt.Errorf("image is too large (%d bytes)", len(data))
	}
	return imageAttachment{
		fileID:   node.ID,
		name:     node.Name,
		mimeType: mimeType,
		dataURL:  "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data),
	}, nil
}

func (s *requestState) hasAttachedAudio(id int64) bool {
	if s == nil || id == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attachedAudios[id]
}

func (s *requestState) hasAttachedImage(id int64) bool {
	if s == nil || id == 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attachedImages[id]
}

// queueImage marks an image for attachment on the next model turn. The same
// file is only attached once per request.
func (s *requestState) queueImage(attachment imageAttachment) bool {
	if s == nil || attachment.fileID == 0 || attachment.dataURL == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.attachedImages == nil {
		s.attachedImages = map[int64]bool{}
	}
	if s.attachedImages[attachment.fileID] {
		return false
	}
	if len(s.attachedImages) >= maxVisionImagesPerTurn {
		return false
	}
	s.attachedImages[attachment.fileID] = true
	s.pendingImages = append(s.pendingImages, attachment)
	return true
}

// queueAudio marks an audio file for attachment on the next model turn.
func (s *requestState) queueAudio(attachment audioAttachment) bool {
	if s == nil || attachment.fileID == 0 || attachment.dataURL == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.attachedAudios == nil {
		s.attachedAudios = map[int64]bool{}
	}
	if s.attachedAudios[attachment.fileID] {
		return false
	}
	if len(s.attachedAudios) >= maxAudioFilesPerTurn {
		return false
	}
	s.attachedAudios[attachment.fileID] = true
	s.pendingAudios = append(s.pendingAudios, attachment)
	return true
}

// injectPendingImages adds queued image and audio parts to the latest user
// message in the request. It runs before every model call, so media loaded by
// a tool during one tool round is visible in the next model round.
func (s *requestState) injectPendingImages(request *ai.ModelRequest) {
	if s == nil || request == nil {
		return
	}
	s.mu.Lock()
	if len(s.pendingImages) == 0 && len(s.pendingAudios) == 0 {
		s.mu.Unlock()
		return
	}
	pending := append([]imageAttachment(nil), s.pendingImages...)
	s.pendingImages = nil
	pendingAudio := append([]audioAttachment(nil), s.pendingAudios...)
	s.pendingAudios = nil
	s.mu.Unlock()

	parts := make([]*ai.Part, 0, len(pending)*2+len(pendingAudio)*2)
	for _, image := range pending {
		parts = append(parts,
			ai.NewTextPart(fmt.Sprintf("\nAttached image file %q (id %d). Inspect this image directly with vision.\n", image.name, image.fileID)),
			ai.NewMediaPart(image.mimeType, image.dataURL),
		)
	}
	for _, audio := range pendingAudio {
		parts = append(parts,
			ai.NewTextPart(fmt.Sprintf("\nAttached audio file %q (id %d). Listen to this audio directly with your audio capability. Transcribe or describe what you hear; never claim that only metadata is available.\n", audio.name, audio.fileID)),
			ai.NewMediaPart(audio.mimeType, audio.dataURL),
		)
	}

	userIndex := -1
	for i := len(request.Messages) - 1; i >= 0; i-- {
		if request.Messages[i] != nil && request.Messages[i].Role == ai.RoleUser {
			userIndex = i
			break
		}
	}
	if userIndex < 0 {
		request.Messages = append(request.Messages, ai.NewUserMessage(parts...))
		return
	}
	var target *ai.Message
	if request.Messages[userIndex] != nil {
		target = request.Messages[userIndex].Clone()
	} else {
		target = ai.NewUserMessage()
	}
	target.Content = append(target.Content, parts...)
	request.Messages[userIndex] = target
}

func knownFileBaseName(name string) string {
	ext := path.Ext(name)
	if ext == "" {
		return name
	}
	return strings.TrimSuffix(name, ext)
}

// findKnownFileIDs matches a file name, base name without extension, or path
// suffix against files observed in this request. Models occasionally pass a
// filename to tools that expect numeric IDs; matching known files makes those
// calls recover safely while still enforcing scope and ACLs afterwards.
func (s *requestState) findKnownFileIDs(raw string) []int64 {
	if s == nil {
		return nil
	}
	needle := strings.ToLower(strings.TrimSpace(raw))
	if needle == "" {
		return nil
	}
	needle = strings.ReplaceAll(needle, "\\", "/")
	if i := strings.LastIndexByte(needle, '/'); i >= 0 {
		needle = needle[i+1:]
	}
	if needle == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var exact, base []int64
	for id, file := range s.knownFiles {
		name := strings.ToLower(file.Name)
		if name == needle {
			exact = append(exact, id)
			continue
		}
		if knownFileBaseName(name) == needle {
			base = append(base, id)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return base
}
