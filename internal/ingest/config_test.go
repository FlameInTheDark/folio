package ingest

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/google/uuid"
)

func TestParseProfileConfig(t *testing.T) {
	if got := parseProfileConfig(nil); got != defaultProfileConfig {
		t.Fatalf("parseProfileConfig(nil) = %+v, want defaults", got)
	}
	if got := parseProfileConfig([]byte("not-json")); got != defaultProfileConfig {
		t.Fatalf("parseProfileConfig(invalid) = %+v, want defaults", got)
	}

	raw := []byte(`{
		"chunk_size": 1000,
		"chunk_overlap": 150,
		"video_frames": 8,
		"video_audio_seconds": 60,
		"pdf_pages": 4,
		"max_media_bytes": 1024,
		"max_text_bytes": 2048
	}`)
	got := parseProfileConfig(raw)
	want := ProfileConfig{
		ChunkSize:         1000,
		ChunkOverlap:      150,
		VideoFrames:       8,
		VideoAudioSeconds: 60,
		PDFPages:          4,
		MaxMediaBytes:     1024,
		MaxTextBytes:      2048,
	}
	if got != want {
		t.Fatalf("parseProfileConfig() = %+v, want %+v", got, want)
	}

	clamped := parseProfileConfig([]byte(`{"chunk_size":100,"chunk_overlap":150}`))
	if clamped.ChunkSize != 100 || clamped.ChunkOverlap != 25 {
		t.Fatalf("overlap should be clamped to chunk_size/4: %+v", clamped)
	}
	clampedOverlap := parseProfileConfig([]byte(`{"chunk_size":100,"chunk_overlap":200}`))
	if clampedOverlap.ChunkOverlap != 25 {
		t.Fatalf("equal overlap should be clamped: %+v", clampedOverlap)
	}

	partial := parseProfileConfig([]byte(`{"chunk_overlap":0,"video_frames":0,"pdf_pages":-1,"max_media_bytes":-1}`))
	if partial.ChunkOverlap != 0 {
		t.Fatalf("explicit zero overlap should be kept: %+v", partial)
	}
	if partial.VideoFrames != defaultProfileConfig.VideoFrames ||
		partial.PDFPages != defaultProfileConfig.PDFPages ||
		partial.MaxMediaBytes != defaultProfileConfig.MaxMediaBytes {
		t.Fatalf("non-positive values should keep defaults: %+v", partial)
	}
}

func TestDefaultProfileConfigJSON(t *testing.T) {
	raw := DefaultProfileConfigJSON()
	var parsed ProfileConfig
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	if parsed != defaultProfileConfig {
		t.Fatalf("round-tripped config = %+v, want %+v", parsed, defaultProfileConfig)
	}
}

func TestVectorEncoding(t *testing.T) {
	if raw, ok := decodeVector(nil); ok || raw != nil {
		t.Fatalf("decodeVector(nil) = %v, %v; want nil, false", raw, ok)
	}
	if raw, ok := decodeVector([]byte{1, 2, 3}); ok || raw != nil {
		t.Fatalf("decodeVector(short) = %v, %v; want nil, false", raw, ok)
	}
	if raw, ok := decodeVector([]byte{}); ok || raw != nil {
		t.Fatalf("decodeVector(empty) = %v, %v; want nil, false", raw, ok)
	}
	input := []float32{0, 1, -2.5, float32(math.Inf(1)), float32(math.NaN())}
	encoded := encodeVector(input)
	if len(encoded) != len(input)*4 {
		t.Fatalf("encoded length = %d, want %d", len(encoded), len(input)*4)
	}
	decoded, ok := decodeVector(encoded)
	if !ok || len(decoded) != len(input) {
		t.Fatalf("decodeVector() = %v, %v", decoded, ok)
	}
	for i := range input {
		if math.IsNaN(float64(input[i])) {
			if !math.IsNaN(float64(decoded[i])) {
				t.Fatalf("decoded[%d] = %v, want NaN", i, decoded[i])
			}
			continue
		}
		if decoded[i] != input[i] {
			t.Fatalf("decoded[%d] = %v, want %v", i, decoded[i], input[i])
		}
	}
	if encoded := encodeVector(nil); len(encoded) != 0 {
		t.Fatalf("encodeVector(nil) length = %d", len(encoded))
	}
}

func TestChunkEmbeddingKey(t *testing.T) {
	base := llm.EmbedInput{Text: "hello", MediaKind: "image", Media: []byte("bytes")}
	key := chunkEmbeddingKey("model", 3, base)
	if key != chunkEmbeddingKey("model", 3, base) {
		t.Fatal("chunkEmbeddingKey should be deterministic")
	}
	if len(key) <= len("embed:chunk:") || key[:len("embed:chunk:")] != "embed:chunk:" {
		t.Fatalf("chunkEmbeddingKey() = %q", key)
	}
	different := []struct {
		name  string
		model string
		dims  int
		input llm.EmbedInput
	}{
		{"model", "other", 3, base},
		{"dims", "model", 4, base},
		{"text", "model", 3, llm.EmbedInput{Text: "other", MediaKind: "image", Media: []byte("bytes")}},
		{"media kind", "model", 3, llm.EmbedInput{Text: "hello", MediaKind: "audio", Media: []byte("bytes")}},
		{"media", "model", 3, llm.EmbedInput{Text: "hello", MediaKind: "image", Media: []byte("other")}},
	}
	for _, tc := range different {
		if got := chunkEmbeddingKey(tc.model, tc.dims, tc.input); got == key {
			t.Errorf("%s change did not change key", tc.name)
		}
	}
}

func TestSplitText(t *testing.T) {
	if parts := splitText("", 10, 0); parts != nil {
		t.Fatalf("splitText(empty) = %#v, want nil", parts)
	}
	parts := splitText("ééééé", 2, 0)
	if len(parts) != 3 {
		t.Fatalf("splitText(unicode) = %#v", parts)
	}
	if parts[0].text != "éé" || parts[0].start != 0 || parts[0].end != 2 {
		t.Fatalf("first part = %+v", parts[0])
	}
	if parts[2].text != "é" || parts[2].start != 4 || parts[2].end != 5 {
		t.Fatalf("last part = %+v", parts[2])
	}
	overlapParts := splitText("abcdef", 4, 2)
	if len(overlapParts) != 2 || overlapParts[0].text != "abcd" || overlapParts[1].text != "cdef" {
		t.Fatalf("splitText(overlap) = %#v", overlapParts)
	}
	clampedParts := splitText("abcdef", 4, 10)
	if len(clampedParts) != 2 || clampedParts[0].text != "abcd" || clampedParts[1].text != "def" {
		t.Fatalf("splitText(clamped overlap) = %#v", clampedParts)
	}
	negativeOverlap := splitText("abcdef", 3, -1)
	if len(negativeOverlap) != 2 || negativeOverlap[0].text != "abc" || negativeOverlap[1].text != "def" {
		t.Fatalf("splitText(negative overlap) = %#v", negativeOverlap)
	}
}

func TestIsTextFile(t *testing.T) {
	textCases := []struct {
		mime string
		name string
	}{
		{"text/plain; charset=utf-8", "a.bin"},
		{"application/json", "a"},
		{"application/xml", "a"},
		{"application/javascript", "a"},
		{"application/yaml", "a"},
		{"application/x-yaml", "a"},
		{"application/octet-stream", "notes.md"},
		{"", "config.yaml"},
	}
	for _, tc := range textCases {
		if !isTextFile(tc.mime, tc.name) {
			t.Errorf("isTextFile(%q, %q) = false, want true", tc.mime, tc.name)
		}
	}
	for _, tc := range []struct{ mime, name string }{
		{"image/png", "photo.png"},
		{"application/octet-stream", "archive.bin"},
	} {
		if isTextFile(tc.mime, tc.name) {
			t.Errorf("isTextFile(%q, %q) = true, want false", tc.mime, tc.name)
		}
	}
}

func TestChunkPointID(t *testing.T) {
	id := chunkPointID(42)
	if id != chunkPointID(42) {
		t.Fatal("chunkPointID should be deterministic")
	}
	if id == chunkPointID(43) {
		t.Fatal("different chunk IDs should produce different point IDs")
	}
	if _, err := uuid.Parse(id); err != nil {
		t.Fatalf("chunkPointID() = %q, not a UUID: %v", id, err)
	}
}
