package ollama

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/ollama/ollama/api"
	"github.com/pkg/errors"
)

// Provider adapts an Ollama server to the llm.Provider interface.
type Provider struct {
	baseURL string
	apiKey  string
	client  *api.Client
	timeout time.Duration
}

func NewProvider(ctx context.Context, cfg llm.ProviderConfig, timeout time.Duration) (*Provider, error) {
	ou, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil || ou.Scheme == "" || ou.Host == "" {
		return nil, errors.New("invalid ollama base url")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := api.NewClient(ou, &http.Client{Timeout: timeout})
	return &Provider{
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:  cfg.APIKey,
		client:  client,
		timeout: timeout,
	}, nil
}

func (p *Provider) Kind() string {
	return "ollama"
}

func (p *Provider) Test(ctx context.Context) error {
	_, err := p.ListModels(ctx)
	return err
}

func (p *Provider) ListModels(ctx context.Context) ([]llm.Model, error) {
	listCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := p.client.List(listCtx)
	if err != nil {
		return nil, errors.Wrap(err, "unable to connect to ollama")
	}
	models := make([]llm.Model, 0, len(resp.Models))
	for _, m := range resp.Models {
		caps := make([]string, 0, len(m.Capabilities))
		for _, capability := range m.Capabilities {
			caps = append(caps, capability.String())
		}
		name := m.Name
		if name == "" {
			name = m.Model
		}
		models = append(models, llm.Model{Name: name, Capabilities: caps})
	}
	return models, nil
}

func (p *Provider) InspectChatModel(ctx context.Context, modelName string) (llm.ChatModelInfo, error) {
	exists, caps, err := CheckChatModel(ctx, p.baseURL, modelName)
	if err != nil {
		return llm.ChatModelInfo{Name: modelName, Reason: "unable to connect to ollama"}, err
	}
	info := llm.ChatModelInfo{Name: modelName, Available: exists}
	if !exists {
		info.Reason = "configured chat model is not installed"
		return info, nil
	}
	info.ToolsEnabled = slices.Contains(caps, "tools")
	info.VisionEnabled = slices.Contains(caps, "vision")
	info.AudioEnabled = slices.Contains(caps, "audio")
	return info, nil
}

func (p *Provider) NewEmbedding(ctx context.Context, modelName string, dimensions, maxConcurrent int, timeout time.Duration) (llm.Embedding, error) {
	if timeout <= 0 {
		timeout = p.timeout
	}
	return NewOllama(ctx, Config{
		Host:                p.baseURL,
		EmbeddingModel:      modelName,
		EmbeddingDimensions: dimensions,
		MaxConcurrent:       maxConcurrent,
		Timeout:             timeout,
	})
}

func (p *Provider) NewDescriber(ctx context.Context, modelName string, maxConcurrent int, timeout time.Duration) (llm.Describer, error) {
	return NewDescriber(ctx, p.baseURL, modelName, maxConcurrent, timeout)
}

func (p *Provider) ChatModelRef(modelName string) string {
	modelName = strings.TrimSpace(modelName)
	if strings.HasPrefix(modelName, "ollama/") {
		return modelName
	}
	return "ollama/" + modelName
}

// IsEmbeddingModel reports whether a model advertises Ollama embedding support.
func IsEmbeddingModel(m llm.Model) bool {
	return slices.Contains(m.Capabilities, "embedding")
}

// CapabilityList is a helper kept for callers that want a stable copy.
func CapabilityList(m api.ListModelResponse) []string {
	caps := make([]string, 0, len(m.Capabilities))
	for _, capability := range m.Capabilities {
		caps = append(caps, capability.String())
	}
	return caps
}
