package ollama

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/FlameInTheDark/filo/internal/llm"
	"github.com/ollama/ollama/api"
	"github.com/ollama/ollama/types/model"
	"github.com/pkg/errors"
)

type Ollama struct {
	client     *api.Client
	model      string
	dimensions int
}

type Config struct {
	Host                string
	Model               string
	EmbeddingDimensions int
}

func NewOllamaEmbedder(ctx context.Context, cfg Config) (*Ollama, error) {
	ou, err := url.Parse(cfg.Host)
	if err != nil {
		return nil, errors.Wrap(err, "unable to parse ollama url")
	}
	client := api.NewClient(ou, &http.Client{Timeout: 5 * time.Second})

	resp, err := client.List(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "unable to connect to ollama")
	}

	if exist := slices.ContainsFunc(resp.Models, func(m api.ListModelResponse) bool {
		return m.Model == cfg.Model
	}); !exist {
		return nil, errors.New("selected ollama model not found")
	}

	return &Ollama{
		client:     client,
		model:      cfg.Model,
		dimensions: cfg.EmbeddingDimensions,
	}, nil
}

func (o *Ollama) embed(ctx context.Context, input []any) ([][]float32, error) {
	resp, err := o.client.Embed(ctx, &api.EmbedRequest{
		Model: o.model,
		Input: input,
	})
	if err != nil {
		return nil, errors.Wrap(err, "unable to generate embedding")
	}
	if len(resp.Embeddings) != len(input) {
		return nil, errors.New("expected different amount of embeddings to be generated")
	}
	for _, v := range resp.Embeddings {
		if len(v) != o.dimensions {
			return nil, errors.New("expected different dimension size to be generated")
		}
	}
	return resp.Embeddings, nil
}

func (o *Ollama) EmbedTexts(ctx context.Context, texts []string) ([][]float32, error) {
	in := make([]any, len(texts))
	for i, t := range texts {
		in[i] = t
	}
	return o.embed(ctx, in)
}

func (o *Ollama) EmbedMedia(ctx context.Context, kind string, data []byte) ([]float32, error) {
	item := map[string]string{kind: base64.StdEncoding.EncodeToString(data)}
	vecs, err := o.embed(ctx, []any{item})
	if err != nil {
		return nil, err
	}
	return vecs[0], nil
}

func (o *Ollama) ListModels(ctx context.Context, capFilter ...string) ([]llm.Model, error) {
	resp, err := o.client.List(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "unable to get ollama models list")
	}
	models := []llm.Model{}
	for _,m := range resp.Models {
		if len(capFilter) > 0 {
			if !slices.ContainsFunc(m.Capabilities, func(c model.Capability) bool {
				return slices.Contains(capFilter, c.String())
			}) {
				continue
			}
		} else {
			models = append(models, convertModel(&m))
		}
	}
	return models, nil
}

func convertModel(m *api.ListModelResponse) llm.Model {
	capabilities := []string{}
	for _, c := range m.Capabilities {
		capabilities = append(capabilities, c.String())
	}
	return llm.Model{
		Name:         m.Name,
		Capabilities: capabilities,
	}
}
