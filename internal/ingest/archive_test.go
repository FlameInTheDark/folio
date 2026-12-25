package ingest

import (
	"strings"
	"testing"
)

func TestArchiveStructureChunks(t *testing.T) {
	cfg := DefaultProfileConfig()
	cfg.ChunkSize = 120
	cfg.ChunkOverlap = 20
	text := "Archive: project.zip\nSummary: 1 folders, 2 files, 2 KB uncompressed\nStructure:\ndocs/\n  readme.md — 1.0 KB\n  guide.md — 1.0 KB\n"
	chunks := archiveStructureChunks("project.zip", text, cfg)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(chunks))
	}
	var combined strings.Builder
	for _, chunk := range chunks {
		if chunk.Source != "archive_structure" {
			t.Fatalf("source = %q", chunk.Source)
		}
		if !strings.HasPrefix(chunk.Input.Text, "title: project.zip | text: ") {
			t.Fatalf("input text = %q", chunk.Input.Text)
		}
		if strings.TrimSpace(chunk.Content) == "" {
			t.Fatal("empty archive chunk content")
		}
		combined.WriteString(chunk.Content)
	}
	if !strings.Contains(combined.String(), "readme.md") || !strings.Contains(combined.String(), "guide.md") {
		t.Fatalf("archive chunk content missing paths: %q", combined.String())
	}
}
