package admin

import (
	"testing"

	"github.com/FlameInTheDark/folio/internal/llm"
)

func TestModelViewCapabilityClassification(t *testing.T) {
	tests := []struct {
		name      string
		model     llm.Model
		chat      bool
		embedding bool
	}{
		{
			name:  "ollama chat model",
			model: llm.Model{Name: "gemma4:e4b", Capabilities: []string{"completion", "vision", "tools"}},
			chat:  true,
		},
		{
			name:      "ollama embedding model with vision",
			model:     llm.Model{Name: "embeddinggemma-2:latest", Capabilities: []string{"embedding", "vision", "audio"}},
			embedding: true,
		},
		{
			name:      "embedding alias",
			model:     llm.Model{Name: "embed-model", Capabilities: []string{"Embeddings"}},
			embedding: true,
		},
		{
			name:  "tools only model",
			model: llm.Model{Name: "tool-model", Capabilities: []string{"tools"}},
			chat:  true,
		},
		{
			name:  "hybrid model",
			model: llm.Model{Name: "hybrid", Capabilities: []string{"completion", "embedding"}},
			chat:  true, embedding: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			view := modelView(tc.model)
			if view.Chat != tc.chat {
				t.Fatalf("chat = %v, want %v", view.Chat, tc.chat)
			}
			if view.Embedding != tc.embedding {
				t.Fatalf("embedding = %v, want %v", view.Embedding, tc.embedding)
			}
		})
	}
}
