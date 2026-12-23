package drive

import (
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
		if got := normalizeMime(tc.provided, tc.name); got != tc.want {
			t.Fatalf("normalizeMime(%q, %q) = %q, want %q", tc.provided, tc.name, got, tc.want)
		}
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
