package ingest

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/google/uuid"
)

func encodeVector(vector []float32) []byte {
	raw := make([]byte, len(vector)*4)
	for index, value := range vector {
		binary.LittleEndian.PutUint32(raw[index*4:], math.Float32bits(value))
	}
	return raw
}

func decodeVector(raw []byte) ([]float32, bool) {
	if len(raw) == 0 || len(raw)%4 != 0 {
		return nil, false
	}
	vector := make([]float32, len(raw)/4)
	for index := range vector {
		vector[index] = math.Float32frombits(binary.LittleEndian.Uint32(raw[index*4:]))
	}
	return vector, true
}

func chunkEmbeddingKey(model string, dims int, input llm.EmbedInput) string {
	h := sha256.New()
	_, _ = h.Write([]byte(input.Text))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(input.MediaKind))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(input.Media)
	return "embed:chunk:" + cache.HashString(model, strconv.Itoa(dims), hex.EncodeToString(h.Sum(nil)))
}

func archiveStructureChunks(name, text string, cfg ProfileConfig) []pendingChunk {
	parts := splitText(text, cfg.ChunkSize, cfg.ChunkOverlap)
	chunks := make([]pendingChunk, 0, len(parts))
	for _, part := range parts {
		content := part.text
		chunks = append(chunks, pendingChunk{
			Input:       llm.EmbedInput{Text: fmt.Sprintf("title: %s | text: %s", name, content)},
			Source:      "archive_structure",
			StartOffset: part.start,
			EndOffset:   part.end,
			Content:     content,
			HashContent: []byte(content),
		})
	}
	return chunks
}

func combineDescriptions(userDescription, aiDescription string, includeAI bool) string {
	parts := make([]string, 0, 2)
	if value := strings.TrimSpace(userDescription); value != "" {
		parts = append(parts, "User description: "+value)
	}
	if includeAI {
		if value := strings.TrimSpace(aiDescription); value != "" {
			parts = append(parts, "AI description: "+value)
		}
	}
	return strings.Join(parts, "\n\n")
}

func splitText(text string, size, overlap int) []textPart {
	runes := []rune(text)
	if len(runes) == 0 {
		return nil
	}
	if size <= 0 {
		size = defaultProfileConfig.ChunkSize
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 4
	}
	parts := make([]textPart, 0, (len(runes)+size-1)/max(1, size-overlap))
	for start := 0; start < len(runes); start += size - overlap {
		end := min(start+size, len(runes))
		chunk := strings.TrimSpace(string(runes[start:end]))
		if chunk != "" {
			parts = append(parts, textPart{text: chunk, start: int32(start), end: int32(end)})
		}
		if end >= len(runes) {
			break
		}
	}
	return parts
}

func isTextFile(mimeType, name string) bool {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if index := strings.IndexByte(mimeType, ';'); index >= 0 {
		mimeType = strings.TrimSpace(mimeType[:index])
	}
	if strings.HasPrefix(mimeType, "text/") ||
		mimeType == "application/json" ||
		mimeType == "application/xml" ||
		mimeType == "application/javascript" ||
		mimeType == "application/x-yaml" ||
		mimeType == "application/yaml" {
		return true
	}
	_, ok := textExtensions[search.Extension(name)]
	return ok
}

func chunkPointID(chunkID int64) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("folio:chunk:"+strconv.FormatInt(chunkID, 10))).String()
}
