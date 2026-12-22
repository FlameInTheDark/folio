package llm

import "context"

// EmbedInput is a single input to an embedding model. Text can be combined
// with a media payload (for example a filename plus an image or audio file).
type EmbedInput struct {
	Text      string
	MediaKind string // "image" or "audio"; empty for text-only input
	Media     []byte
}

type Embedding interface {
	Embed(ctx context.Context, inputs []EmbedInput) ([][]float32, error)
}
