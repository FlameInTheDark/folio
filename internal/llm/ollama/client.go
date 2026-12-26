package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Client is a small Ollama HTTP API client covering the endpoints Folio uses:
// /api/tags, /api/embed and non-streaming /api/chat.
type Client struct {
	base *url.URL
	http *http.Client
}

type ImageData []byte

type Message struct {
	Role    string      `json:"role"`
	Content string      `json:"content"`
	Images  []ImageData `json:"images,omitempty"`
}

type ChatRequest struct {
	Model    string         `json:"model"`
	Messages []Message      `json:"messages"`
	Stream   bool           `json:"stream"`
	Think    *bool          `json:"think,omitempty"`
	Options  map[string]any `json:"options,omitempty"`
}

type ChatResponse struct {
	Model   string  `json:"model"`
	Message Message `json:"message"`
	Done    bool    `json:"done"`
}

type EmbedRequest struct {
	Model      string `json:"model"`
	Input      any    `json:"input"`
	Dimensions int    `json:"dimensions,omitempty"`
}

type EmbedResponse struct {
	Model      string      `json:"model"`
	Embeddings [][]float32 `json:"embeddings"`
}

type ListModelResponse struct {
	Name         string   `json:"name"`
	Model        string   `json:"model"`
	Capabilities []string `json:"capabilities,omitempty"`
}

type ListResponse struct {
	Models []ListModelResponse `json:"models"`
}

func NewClient(base *url.URL, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{base: base, http: httpClient}
}

func (c *Client) doJSON(ctx context.Context, method, path string, input, output any) error {
	var body io.Reader
	if input != nil {
		raw, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base.JoinPath(path).String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var parsed struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &parsed)
		message := strings.TrimSpace(parsed.Error)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if len(message) > 512 {
			message = message[:512]
		}
		return fmt.Errorf("ollama %s %s failed (%s): %s", method, path, resp.Status, message)
	}
	if output == nil {
		return nil
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return err
	}
	return nil
}

func (c *Client) List(ctx context.Context) (*ListResponse, error) {
	var response ListResponse
	if err := c.doJSON(ctx, http.MethodGet, "/api/tags", nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) Embed(ctx context.Context, request *EmbedRequest) (*EmbedResponse, error) {
	var response EmbedResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/embed", request, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

func (c *Client) Chat(ctx context.Context, request *ChatRequest) (*ChatResponse, error) {
	var response ChatResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/chat", request, &response); err != nil {
		return nil, err
	}
	return &response, nil
}
