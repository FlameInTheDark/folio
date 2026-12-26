package ollama

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/pkg/errors"
)

type Ollama struct {
	client     *Client
	model      string
	dimensions int
	limiter    chan struct{}
}

type Config struct {
	Host                string
	EmbeddingModel      string
	EmbeddingDimensions int
	MaxConcurrent       int
	Timeout             time.Duration
}

func NewOllama(ctx context.Context, cfg Config) (*Ollama, error) {
	ou, err := url.Parse(cfg.Host)
	if err != nil {
		return nil, errors.Wrap(err, "unable to parse ollama url")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	client := NewClient(ou, &http.Client{Timeout: timeout})
	listCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	resp, err := client.List(listCtx)
	if err != nil {
		return nil, errors.Wrap(err, "unable to connect to ollama")
	}

	if exist := slices.ContainsFunc(resp.Models, func(m ListModelResponse) bool {
		return m.Model == cfg.EmbeddingModel || m.Name == cfg.EmbeddingModel
	}); !exist {
		return nil, errors.New("selected ollama model not found")
	}

	maxConcurrent := cfg.MaxConcurrent
	if maxConcurrent <= 0 {
		maxConcurrent = 1
	}

	return &Ollama{
		client:     client,
		model:      cfg.EmbeddingModel,
		dimensions: cfg.EmbeddingDimensions,
		limiter:    make(chan struct{}, maxConcurrent),
	}, nil
}

// Embed generates embeddings for each input. Calls are serialized behind a
// provider-wide semaphore because local embedding models are often slow or
// unstable when multiple requests run concurrently.
func (o *Ollama) Embed(ctx context.Context, inputs []llm.EmbedInput) ([][]float32, error) {
	if len(inputs) == 0 {
		return [][]float32{}, nil
	}

	select {
	case o.limiter <- struct{}{}:
		defer func() { <-o.limiter }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	in := make([]any, len(inputs))
	for i, input := range inputs {
		if input.MediaKind == "" || len(input.Media) == 0 {
			in[i] = input.Text
			continue
		}
		item := map[string]string{
			input.MediaKind: base64.StdEncoding.EncodeToString(input.Media),
		}
		if strings.TrimSpace(input.Text) != "" {
			item["text"] = input.Text
		}
		in[i] = item
	}

	req := &EmbedRequest{
		Model: o.model,
		Input: in,
	}
	if o.dimensions > 0 {
		req.Dimensions = o.dimensions
	}
	resp, err := o.client.Embed(ctx, req)
	if err != nil {
		return nil, errors.Wrap(err, "unable to generate embedding")
	}
	if len(resp.Embeddings) != len(inputs) {
		return nil, errors.New("expected different amount of embeddings to be generated")
	}
	for _, v := range resp.Embeddings {
		if o.dimensions > 0 && len(v) != o.dimensions {
			return nil, errors.New("expected different dimension size to be generated")
		}
	}
	return resp.Embeddings, nil
}

func (o *Ollama) ListModels(ctx context.Context, capFilter ...string) ([]llm.Model, error) {
	resp, err := o.client.List(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get ollama models list")
	}
	models := []llm.Model{}
	for _, m := range resp.Models {
		if len(capFilter) > 0 {
			if !slices.ContainsFunc(m.Capabilities, func(c string) bool {
				return slices.Contains(capFilter, c)
			}) {
				continue
			}
			models = append(models, convertModel(&m))
		} else {
			models = append(models, convertModel(&m))
		}
	}
	return models, nil
}

func convertModel(m *ListModelResponse) llm.Model {
	capabilities := append([]string(nil), m.Capabilities...)
	name := m.Name
	if name == "" {
		name = m.Model
	}
	return llm.Model{
		Name:         name,
		Capabilities: capabilities,
	}
}
