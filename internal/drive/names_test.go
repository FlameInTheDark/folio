package drive

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestValidateName(t *testing.T) {
	valid := []string{"README.md", "My Folder", "report-2026.xlsx", ".env", "файл.txt"}
	for _, name := range valid {
		if err := ValidateName(name); err != nil {
			t.Fatalf("ValidateName(%q) = %v, want nil", name, err)
		}
	}
	invalid := []string{"", ".", "..", "a/b", `a\b`, "a:b", "a*b", "a?b", "a|b", "a<b", `a"b`,
		"trailing ", "trailing.", "CON", "nul.txt", "COM1.log", "bad\nname", string([]byte{0xff})}
	for _, name := range invalid {
		if err := ValidateName(name); err == nil {
			t.Fatalf("ValidateName(%q) = nil, want error", name)
		}
	}
}

func TestNormalizeMime(t *testing.T) {
	cases := []struct {
		provided string
		name     string
		want     string
	}{
		{"text/plain; charset=utf-8", "notes.txt", "text/plain"},
		{"application/octet-stream", "document.pdf", "application/pdf"},
		{"application/json", "data.txt", "application/json"},
		{"", "photo.jpeg", "image/jpeg"},
		{"", "unknown.folioext", "application/octet-stream"},
	}
	for _, tc := range cases {
		if got := NormalizeMime(tc.provided, tc.name); got != tc.want {
			t.Fatalf("NormalizeMime(%q, %q) = %q, want %q", tc.provided, tc.name, got, tc.want)
		}
	}
}

func TestSplitTreePath(t *testing.T) {
	valid := []struct {
		rel  string
		want []string
	}{
		{"", nil},
		{"/", nil},
		{"///", nil},
		{"a", []string{"a"}},
		{"/a/b/", []string{"a", "b"}},
		{"Folder/File name.txt", []string{"Folder", "File name.txt"}},
	}
	for _, tc := range valid {
		got, err := SplitTreePath(tc.rel)
		if err != nil {
			t.Fatalf("SplitTreePath(%q) error = %v", tc.rel, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("SplitTreePath(%q) = %v, want %v", tc.rel, got, tc.want)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("SplitTreePath(%q) = %v, want %v", tc.rel, got, tc.want)
			}
		}
	}
	for _, rel := range []string{"a/../b", "a/./b", "a//b", `/a\b`, "a\x00b"} {
		if _, err := SplitTreePath(rel); err == nil {
			t.Errorf("SplitTreePath(%q) = nil error, want error", rel)
		}
	}
}

func TestIngestDefaultConfigJSON(t *testing.T) {
	raw := ingestDefaultConfig()
	if len(raw) == 0 {
		t.Fatal("ingestDefaultConfig() returned empty config")
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("ingestDefaultConfig() is not valid JSON: %v", err)
	}
	if parsed["chunk_size"] == nil {
		t.Fatalf("ingestDefaultConfig() missing chunk_size: %s", raw)
	}
}

func TestETag(t *testing.T) {
	version := int64(42)
	file := nodes.Node{ID: 1, Kind: nodes.NodeKindFile, CurrentVersionID: &version}
	if got := ETag(file); got != "v42" {
		t.Fatalf("file ETag = %q, want v42", got)
	}
	folder := nodes.Node{ID: 7, Kind: nodes.NodeKindFolder, ModifiedAt: pgtype.Timestamptz{Time: time.Unix(100, 0).UTC(), Valid: true}}
	if got := ETag(folder); got != "f7-100000000000" {
		t.Fatalf("folder ETag = %q", got)
	}
}
