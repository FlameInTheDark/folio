package admin

import (
	"reflect"
	"testing"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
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

// setEverything gives every field a non-zero value, so a field that a
// conversion forgets comes back as zero.
func setEverything(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			setEverything(v.Field(i))
		}
	case reflect.Bool:
		v.SetBool(true)
	case reflect.String:
		v.SetString("x")
	case reflect.Int, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(0.5)
	}
}

func TestSettingsSurviveRoundTrip(t *testing.T) {
	var settings adminservice.Settings
	setEverything(reflect.ValueOf(&settings).Elem())
	if got := convertSettingsToService(convertSettings(settings)); !reflect.DeepEqual(got, settings) {
		t.Fatalf("settings changed in conversion:\n got %+v\nwant %+v", got, settings)
	}
}
