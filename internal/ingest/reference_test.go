package ingest

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestReferenceEmbeddingInputsTextAndImage(t *testing.T) {
	ctx := context.Background()
	textInputs, err := ReferenceEmbeddingInputs(ctx, "notes.txt", "text/plain", []byte("remember the milk and call the dentist"), true)
	if err != nil {
		t.Fatalf("text reference error = %v", err)
	}
	if len(textInputs) != 1 {
		t.Fatalf("text inputs = %d, want 1", len(textInputs))
	}
	if !strings.Contains(textInputs[0].Text, "title: notes.txt") || !strings.Contains(textInputs[0].Text, "remember the milk") {
		t.Fatalf("text input = %q", textInputs[0].Text)
	}
	if textInputs[0].MediaKind != "" {
		t.Fatalf("text input media kind = %q", textInputs[0].MediaKind)
	}

	image := []byte("\x89PNG\r\n\x1a\nfake-image-bytes")
	imageInputs, err := ReferenceEmbeddingInputs(ctx, "photo.png", "image/png", image, true)
	if err != nil {
		t.Fatalf("image reference error = %v", err)
	}
	if len(imageInputs) != 1 || imageInputs[0].MediaKind != "image" || string(imageInputs[0].Media) != string(image) {
		t.Fatalf("image inputs = %+v", imageInputs)
	}
	if _, err := ReferenceEmbeddingInputs(ctx, "photo.png", "image/png", image, false); !errors.Is(err, ErrEmptyFile) {
		t.Fatalf("image with media processing disabled error = %v, want ErrEmptyFile", err)
	}
}

func TestReferenceEmbeddingInputsErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := ReferenceEmbeddingInputs(ctx, "empty.txt", "text/plain", nil, true); !errors.Is(err, ErrEmptyFile) {
		t.Fatalf("empty reference error = %v, want ErrEmptyFile", err)
	}
	if _, err := ReferenceEmbeddingInputs(ctx, "archive.xyz", "application/octet-stream", []byte("data"), true); !errors.Is(err, ErrUnsupportedFile) {
		t.Fatalf("unsupported reference error = %v, want ErrUnsupportedFile", err)
	}
}
