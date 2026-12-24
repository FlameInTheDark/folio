package llm

import (
	"context"
	"time"
)

// Model describes a model exposed by an AI provider.
type Model struct {
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// ChatModelInfo describes whether a chat model can be used and what it supports.
type ChatModelInfo struct {
	Name          string
	Available     bool
	ToolsEnabled  bool
	VisionEnabled bool
	AudioEnabled  bool
	Reason        string
}

// ProviderConfig is the runtime configuration for an AI provider.
type ProviderConfig struct {
	ID      int64
	Kind    string
	Name    string
	BaseURL string
	APIKey  string
}

const (
	KindOllama           = "ollama"
	KindOpenRouter       = "openrouter"
	KindOpenAICompatible = "openai-compatible"
)

// Provider is the adapter contract implemented by AI provider backends.
// The admin panel currently ships with Ollama, but additional providers can
// implement this interface without changing settings storage or admin APIs.
type Provider interface {
	Kind() string
	ListModels(ctx context.Context) ([]Model, error)
	Test(ctx context.Context) error
	InspectChatModel(ctx context.Context, model string) (ChatModelInfo, error)
	NewEmbedding(ctx context.Context, model string, dimensions, maxConcurrent int, timeout time.Duration) (Embedding, error)
	NewDescriber(ctx context.Context, model string, maxConcurrent int, timeout time.Duration) (Describer, error)
	ChatModelRef(model string) string
}
