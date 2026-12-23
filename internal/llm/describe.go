package llm

import "context"

// DescriptionInput contains the extracted material a language model can use to
// create a concise document description.
type DescriptionInput struct {
	FileName  string
	MimeType  string
	Text      string
	Images    [][]byte
	Audio     []byte
	AudioMime string
}

// Describer creates a short natural-language description of a file.
type Describer interface {
	Describe(ctx context.Context, input DescriptionInput) (string, error)
}
