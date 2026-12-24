package openaicompat

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/FlameInTheDark/folio/internal/llm"
)

type Embedding struct {
	provider   *Provider
	model      string
	dimensions int
	client     *http.Client
	limiter    chan struct{}
}

func (e *Embedding) Embed(ctx context.Context, inputs []llm.EmbedInput) ([][]float32, error) {
	if len(inputs) == 0 {
		return [][]float32{}, nil
	}
	select {
	case e.limiter <- struct{}{}:
		defer func() { <-e.limiter }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	texts := make([]string, len(inputs))
	for i, input := range inputs {
		if input.MediaKind != "" && len(input.Media) > 0 {
			return nil, errors.New("this embedding provider does not support image or audio embeddings")
		}
		texts[i] = input.Text
	}
	body := map[string]any{
		"model": e.model,
		"input": texts,
	}
	if e.dimensions > 0 {
		body["dimensions"] = e.dimensions
	}
	var payload struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err := e.provider.doJSONWithClient(ctx, e.client, http.MethodPost, "/embeddings", body, &payload); err != nil {
		return nil, err
	}
	if len(payload.Data) != len(inputs) {
		return nil, fmt.Errorf("embedding provider returned %d vectors for %d inputs", len(payload.Data), len(inputs))
	}
	vectors := make([][]float32, len(inputs))
	seen := make([]bool, len(inputs))
	for i, item := range payload.Data {
		index := item.Index
		if index < 0 || index >= len(inputs) || seen[index] {
			index = i
		}
		if seen[index] {
			for j := range seen {
				if !seen[j] {
					index = j
					break
				}
			}
		}
		if seen[index] {
			return nil, errors.New("embedding provider returned duplicate vector indexes")
		}
		if e.dimensions > 0 && len(item.Embedding) != e.dimensions {
			return nil, fmt.Errorf("embedding provider returned %d dimensions, expected %d", len(item.Embedding), e.dimensions)
		}
		vector := make([]float32, len(item.Embedding))
		for j, value := range item.Embedding {
			vector[j] = float32(value)
		}
		vectors[index] = vector
		seen[index] = true
	}
	return vectors, nil
}
