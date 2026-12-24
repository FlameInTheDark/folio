package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/FlameInTheDark/folio/internal/llm"
	searchutil "github.com/FlameInTheDark/folio/internal/search"
)

const maxReferenceEmbeddingInputs = 4

var (
	// ErrUnsupportedFile reports that the reference file type cannot be embedded.
	ErrUnsupportedFile = errUnsupported
	// ErrEmptyFile reports that the reference file produced no embeddable content.
	ErrEmptyFile = errEmpty
)

// ReferenceEmbeddingInputs extracts embeddable inputs from an attached reference
// file using the same extraction rules and input formatting as library ingestion.
// This lets a reference file be embedded and compared against indexed files.
func ReferenceEmbeddingInputs(ctx context.Context, name, mimeType string, raw []byte, processMedia bool) ([]llm.EmbedInput, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "reference"
	}
	if len(raw) == 0 {
		return nil, errEmpty
	}
	cfg := defaultProfileConfig
	fileType := searchutil.FileType(mimeType, name)
	chunks := make([]pendingChunk, 0, maxReferenceEmbeddingInputs)
	switch {
	case isTextFile(mimeType, name):
		if int64(len(raw)) > cfg.MaxTextBytes {
			raw = raw[:cfg.MaxTextBytes]
		}
		text := strings.ToValidUTF8(string(raw), "")
		text = strings.ReplaceAll(text, "\x00", "")
		for _, part := range splitText(text, cfg.ChunkSize, cfg.ChunkOverlap) {
			chunks = append(chunks, pendingChunk{
				Input:   llm.EmbedInput{Text: fmt.Sprintf("title: %s | text: %s", name, part.text)},
				Source:  "text",
				Content: part.text,
			})
			if len(chunks) >= maxReferenceEmbeddingInputs {
				break
			}
		}
	case isOfficeFile(name, mimeType):
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return nil, errors.New("office document is too large to embed")
		}
		officeChunks, err := extractOfficeChunks(name, mimeType, raw, cfg)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, officeChunks...)
	case fileType == "image":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return nil, errors.New("image is too large to embed")
		}
		text := fmt.Sprintf("title: %s | text: image", name)
		chunks = append(chunks, pendingChunk{
			Input:   llm.EmbedInput{Text: text, MediaKind: "image", Media: raw},
			Source:  "image",
			Content: text,
		})
	case fileType == "audio":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return nil, errors.New("audio file is too large to embed")
		}
		media, err := extractAudioMedia(ctx, name, raw, cfg)
		if err != nil {
			return nil, err
		}
		for _, item := range media {
			chunks = append(chunks, pendingChunk{
				Input:   llm.EmbedInput{Text: item.Text, MediaKind: item.Kind, Media: item.Data},
				Source:  item.Source,
				Content: item.Content,
			})
			if len(chunks) >= maxReferenceEmbeddingInputs {
				break
			}
		}
	case fileType == "video":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return nil, errors.New("video file is too large to embed")
		}
		media, err := extractVideoMedia(ctx, name, raw, cfg)
		if err != nil {
			return nil, err
		}
		for _, item := range media {
			chunks = append(chunks, pendingChunk{
				Input:   llm.EmbedInput{Text: item.Text, MediaKind: item.Kind, Media: item.Data},
				Source:  item.Source,
				Content: item.Content,
			})
			if len(chunks) >= maxReferenceEmbeddingInputs {
				break
			}
		}
	case fileType == "pdf":
		if int64(len(raw)) > cfg.MaxMediaBytes {
			return nil, errors.New("pdf file is too large to embed")
		}
		pdfChunks, err := extractPDFChunks(ctx, name, raw, cfg, processMedia)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, pdfChunks...)
	default:
		return nil, errUnsupported
	}

	if !processMedia {
		filtered := chunks[:0]
		for _, chunk := range chunks {
			if chunk.Input.MediaKind == "" {
				filtered = append(filtered, chunk)
			}
		}
		chunks = filtered
	}
	if len(chunks) == 0 {
		return nil, errEmpty
	}
	if len(chunks) > maxReferenceEmbeddingInputs {
		chunks = chunks[:maxReferenceEmbeddingInputs]
	}
	inputs := make([]llm.EmbedInput, 0, len(chunks))
	for _, chunk := range chunks {
		inputs = append(inputs, chunk.Input)
	}
	return inputs, nil
}
