package llm

import "context"

type Embedding interface {
	EmbedTexts(ctx context.Context, texts []string) ([][]float32, error)
	EmbedMedia(ctx context.Context, kind string, data []byte) ([]float32, error)
}
