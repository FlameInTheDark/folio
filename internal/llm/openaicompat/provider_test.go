package openaicompat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
)

func testServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[
				{"id":"vendor/demo-chat","supported_parameters":["tools","tool_choice"],"architecture":{"input_modalities":["text","image"]}},
				{"id":"text-embedding-demo"}
			]}`))
		case "/v1/embeddings":
			_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1,2,3]},{"index":1,"embedding":[4,5,6]}]}`))
		case "/v1/chat/completions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if _, streaming := body["stream"]; streaming {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = w.Write([]byte("data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"demo\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello\"},\"finish_reason\":null}]}\n\n"))
				_, _ = w.Write([]byte("data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"demo\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n"))
				_, _ = w.Write([]byte("data: [DONE]\n\n"))
				return
			}
			_, _ = w.Write([]byte(`{"id":"x","object":"chat.completion","created":1,"model":"demo","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestProviderModelsChatEmbeddingAndDescriber(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()
	ctx := context.Background()
	provider, err := NewProvider(ctx, llm.ProviderConfig{
		ID:      7,
		Kind:    llm.KindOpenAICompatible,
		Name:    "Test API",
		BaseURL: srv.URL + "/v1",
		APIKey:  "secret",
	}, 2*time.Second)
	if err != nil {
		t.Fatalf("NewProvider() error = %v", err)
	}
	if provider.Kind() != llm.KindOpenAICompatible {
		t.Fatalf("Kind() = %q", provider.Kind())
	}
	models, err := provider.ListModels(ctx)
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %+v", models)
	}
	info, err := provider.InspectChatModel(ctx, "vendor/demo-chat")
	if err != nil {
		t.Fatalf("InspectChatModel() error = %v", err)
	}
	if !info.Available || !info.ToolsEnabled || !info.VisionEnabled || info.AudioEnabled {
		t.Fatalf("chat model info = %+v", info)
	}

	embedder, err := provider.NewEmbedding(ctx, "text-embedding-demo", 3, 1, 2*time.Second)
	if err != nil {
		t.Fatalf("NewEmbedding() error = %v", err)
	}
	vectors, err := embedder.Embed(ctx, []llm.EmbedInput{{Text: "one"}, {Text: "two"}})
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}
	if len(vectors) != 2 || len(vectors[0]) != 3 || vectors[0][0] != 1 || vectors[1][2] != 6 {
		t.Fatalf("vectors = %+v", vectors)
	}

	describer, err := provider.NewDescriber(ctx, "vendor/demo-chat", 1, 2*time.Second)
	if err != nil {
		t.Fatalf("NewDescriber() error = %v", err)
	}
	description, err := describer.Describe(ctx, llm.DescriptionInput{FileName: "notes.txt", MimeType: "text/plain", Text: "hello"})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if description != "hello" {
		t.Fatalf("description = %q", description)
	}
}

func TestProviderRegistersGenkitModelWithSlashName(t *testing.T) {
	srv := testServer(t)
	defer srv.Close()
	ctx := context.Background()
	provider, err := NewProvider(ctx, llm.ProviderConfig{
		ID:      9,
		Kind:    llm.KindOpenRouter,
		Name:    "OpenRouter",
		BaseURL: srv.URL + "/v1",
		APIKey:  "secret",
	}, 2*time.Second)
	if err != nil {
		t.Fatalf("NewProvider() error = %v", err)
	}
	info, err := provider.InspectChatModel(ctx, "vendor/demo-chat")
	if err != nil || !info.Available {
		t.Fatalf("InspectChatModel() = %+v, %v", info, err)
	}
	g := genkit.Init(ctx)
	if err := provider.RegisterChatModel(ctx, g, "vendor/demo-chat", info); err != nil {
		t.Fatalf("RegisterChatModel() error = %v", err)
	}
	ref := provider.ChatModelRef("vendor/demo-chat")
	if !strings.Contains(ref, "vendor/demo-chat") {
		t.Fatalf("model ref = %q", ref)
	}
	response, err := genkit.Generate(ctx, g,
		ai.WithModelName(ref),
		ai.WithMessages(ai.NewUserTextMessage("hi")),
		ai.WithConfig(map[string]any{"temperature": 0.2, "max_tokens": 64}),
	)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if response.Text() != "hello" {
		t.Fatalf("generated text = %q", response.Text())
	}
}
