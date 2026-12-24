package openaicompat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/firebase/genkit/go/core/api"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/compat_oai"
)

const (
	DefaultOpenRouterBaseURL = "https://openrouter.ai/api/v1"
	DefaultOpenAIBaseURL     = "https://api.openai.com/v1"
)

// Provider adapts OpenRouter and other OpenAI-compatible APIs to llm.Provider.
type Provider struct {
	kind       string
	name       string
	baseURL    string
	apiKey     string
	prefix     string
	httpClient *http.Client
	timeout    time.Duration
}

func NewProvider(ctx context.Context, cfg llm.ProviderConfig, timeout time.Duration) (*Provider, error) {
	kind := strings.ToLower(strings.TrimSpace(cfg.Kind))
	switch kind {
	case llm.KindOpenRouter, llm.KindOpenAICompatible:
	default:
		return nil, fmt.Errorf("unsupported OpenAI-compatible provider kind %q", kind)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" && kind == llm.KindOpenRouter {
		baseURL = DefaultOpenRouterBaseURL
	}
	if baseURL == "" {
		return nil, errors.New("provider base URL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("provider base URL must be a valid http(s) URL")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	sum := sha256.Sum256([]byte(kind + "\x00" + baseURL + "\x00" + cfg.APIKey))
	prefixBase := "oai"
	if kind == llm.KindOpenRouter {
		prefixBase = "or"
	}
	prefix := fmt.Sprintf("%s-%d-%s", prefixBase, cfg.ID, hex.EncodeToString(sum[:4]))
	return &Provider{
		kind:       kind,
		name:       strings.TrimSpace(cfg.Name),
		baseURL:    baseURL,
		apiKey:     strings.TrimSpace(cfg.APIKey),
		prefix:     prefix,
		httpClient: &http.Client{Timeout: timeout},
		timeout:    timeout,
	}, nil
}

func (p *Provider) Kind() string { return p.kind }

func (p *Provider) ChatModelRef(modelName string) string {
	return p.prefix + "/" + p.bareModel(modelName)
}

func (p *Provider) bareModel(modelName string) string {
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return ""
	}
	if rest, ok := strings.CutPrefix(modelName, p.prefix+"/"); ok {
		return rest
	}
	if p.kind == llm.KindOpenRouter {
		if rest, ok := strings.CutPrefix(modelName, "openrouter/"); ok {
			return rest
		}
	}
	if p.kind == llm.KindOpenAICompatible {
		if rest, ok := strings.CutPrefix(modelName, "openai-compatible/"); ok {
			return rest
		}
	}
	return modelName
}

func (p *Provider) Test(ctx context.Context) error {
	_, err := p.ListModels(ctx)
	return err
}

type listedModel struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	SupportedParameters []string `json:"supported_parameters"`
	Architecture        struct {
		InputModalities  []string `json:"input_modalities"`
		OutputModalities []string `json:"output_modalities"`
	} `json:"architecture"`
}

type modelsResponse struct {
	Data []listedModel `json:"data"`
}

func (p *Provider) ListModels(ctx context.Context) ([]llm.Model, error) {
	listCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var payload modelsResponse
	if err := p.doJSON(listCtx, http.MethodGet, "/models", nil, &payload); err != nil {
		return nil, err
	}
	models := make([]llm.Model, 0, len(payload.Data))
	seen := make(map[string]bool, len(payload.Data))
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, llm.Model{Name: id, Capabilities: modelCapabilities(id, item)})
	}
	sort.SliceStable(models, func(i, j int) bool {
		return strings.ToLower(models[i].Name) < strings.ToLower(models[j].Name)
	})
	return models, nil
}

func modelCapabilities(id string, item listedModel) []string {
	lowerID := strings.ToLower(id)
	if looksLikeEmbeddingModel(lowerID) {
		return []string{"embedding"}
	}
	caps := []string{"completion"}
	tools := true
	if len(item.SupportedParameters) > 0 {
		params := make([]string, 0, len(item.SupportedParameters))
		for _, parameter := range item.SupportedParameters {
			params = append(params, strings.ToLower(strings.TrimSpace(parameter)))
		}
		tools = slices.Contains(params, "tools") || slices.Contains(params, "tool_choice")
	}
	if tools {
		caps = append(caps, "tools")
	}
	vision := hasModality(item.Architecture.InputModalities, "image") || looksLikeVisionModel(lowerID)
	audio := hasModality(item.Architecture.InputModalities, "audio") || strings.Contains(lowerID, "audio") || strings.Contains(lowerID, "omni")
	if vision {
		caps = append(caps, "vision")
	}
	if audio {
		caps = append(caps, "audio")
	}
	return caps
}

func hasModality(values []string, needle string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), needle) {
			return true
		}
	}
	return false
}

func looksLikeEmbeddingModel(id string) bool {
	return strings.Contains(id, "embed") || strings.HasPrefix(id, "bge-") || strings.HasPrefix(id, "e5-")
}

func looksLikeVisionModel(id string) bool {
	for _, marker := range []string{
		"gpt-4o", "gpt-4.1", "gpt-5", "gpt-6", "vision", "-vl", "vl-", "llava",
		"pixtral", "claude", "gemini", "omni", "llama-4",
	} {
		if strings.Contains(id, marker) {
			return true
		}
	}
	return false
}

func (p *Provider) InspectChatModel(ctx context.Context, modelName string) (llm.ChatModelInfo, error) {
	modelName = p.bareModel(modelName)
	if modelName == "" {
		return llm.ChatModelInfo{Reason: "chat model is not configured"}, nil
	}
	models, err := p.ListModels(ctx)
	if err != nil {
		return llm.ChatModelInfo{Name: modelName, Reason: "unable to connect to provider"}, err
	}
	for _, model := range models {
		if model.Name != modelName && !strings.EqualFold(model.Name, modelName) {
			continue
		}
		caps := make(map[string]bool, len(model.Capabilities))
		for _, cap := range model.Capabilities {
			caps[cap] = true
		}
		return llm.ChatModelInfo{
			Name:          modelName,
			Available:     true,
			ToolsEnabled:  caps["tools"],
			VisionEnabled: caps["vision"],
			AudioEnabled:  caps["audio"],
		}, nil
	}
	return llm.ChatModelInfo{Name: modelName, Available: false, Reason: "configured chat model is not available on this provider"}, nil
}

// RegisterChatModel registers a Genkit chat model action for this provider.
// It lets the active provider switch at runtime without restarting the backend.
func (p *Provider) RegisterChatModel(ctx context.Context, g *genkit.Genkit, modelName string, info llm.ChatModelInfo) error {
	if g == nil {
		return errors.New("Genkit is not initialized")
	}
	modelName = p.bareModel(modelName)
	if modelName == "" {
		return errors.New("chat model is empty")
	}
	ref := p.ChatModelRef(modelName)
	if genkit.LookupAction(g, api.KeyFromName(api.ActionTypeModel, ref)) != nil {
		return nil
	}
	compat := &compat_oai.OpenAICompatible{
		Provider: p.prefix,
		APIKey:   p.apiKey,
		BaseURL:  p.baseURL,
	}
	compat.Init(ctx)
	options := compat_oai.DefaultModelOptions()
	if options.Supports != nil {
		supports := *options.Supports
		supports.Tools = info.ToolsEnabled
		supports.ToolChoice = info.ToolsEnabled
		supports.Media = info.VisionEnabled || info.AudioEnabled
		options.Supports = &supports
	}
	genkit.RegisterAction(g, compat.NewModel(modelName, options))
	return nil
}

func (p *Provider) NewEmbedding(ctx context.Context, modelName string, dimensions, maxConcurrent int, timeout time.Duration) (llm.Embedding, error) {
	modelName = p.bareModel(modelName)
	if modelName == "" {
		return nil, errors.New("embedding model is empty")
	}
	models, err := p.ListModels(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to connect to provider: %w", err)
	}
	found := false
	for _, model := range models {
		if model.Name == modelName || strings.EqualFold(model.Name, modelName) {
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("selected embedding model not found on this provider")
	}
	if timeout <= 0 {
		timeout = p.timeout
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 1
	}
	return &Embedding{
		provider:   p,
		model:      modelName,
		dimensions: dimensions,
		client:     &http.Client{Timeout: timeout},
		limiter:    make(chan struct{}, maxConcurrent),
	}, nil
}

func (p *Provider) NewDescriber(ctx context.Context, modelName string, maxConcurrent int, timeout time.Duration) (llm.Describer, error) {
	modelName = p.bareModel(modelName)
	if modelName == "" {
		return nil, errors.New("description model is empty")
	}
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	if maxConcurrent <= 0 {
		maxConcurrent = 1
	}
	return &Describer{
		provider: p,
		model:    modelName,
		client:   &http.Client{Timeout: timeout},
		limiter:  make(chan struct{}, maxConcurrent),
	}, nil
}

func (p *Provider) doJSON(ctx context.Context, method, path string, body any, out any) error {
	return p.doJSONWithClient(ctx, p.httpClient, method, path, body, out)
}

func (p *Provider) doJSONWithClient(ctx context.Context, client *http.Client, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	if p.kind == llm.KindOpenRouter {
		req.Header.Set("X-Title", "Folio")
	}
	if client == nil {
		client = p.httpClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("unable to connect to provider: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("unable to read provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s", providerErrorMessage(resp.StatusCode, raw))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("provider returned invalid JSON: %w", err)
		}
	}
	return nil
}

func providerErrorMessage(status int, raw []byte) string {
	var parsed struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil {
		switch value := parsed.Error.(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return fmt.Sprintf("provider error (%d): %s", status, strings.TrimSpace(value))
			}
		case map[string]any:
			if message, _ := value["message"].(string); strings.TrimSpace(message) != "" {
				return fmt.Sprintf("provider error (%d): %s", status, strings.TrimSpace(message))
			}
		}
		if strings.TrimSpace(parsed.Message) != "" {
			return fmt.Sprintf("provider error (%d): %s", status, strings.TrimSpace(parsed.Message))
		}
	}
	text := strings.TrimSpace(string(raw))
	if len(text) > 300 {
		text = text[:300]
	}
	if text == "" {
		return fmt.Sprintf("provider error (%d)", status)
	}
	return fmt.Sprintf("provider error (%d): %s", status, text)
}

func providerName(p *Provider) string {
	if p.name != "" {
		return p.name
	}
	if p.kind == llm.KindOpenRouter {
		return "OpenRouter"
	}
	return "OpenAI-compatible provider"
}
