package archive

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/FlameInTheDark/folio/internal/storage"
)

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatalf("Create(%q) error = %v", name, err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatalf("Write(%q) error = %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	return buf.Bytes()
}

func TestParseZipBuildsImplicitTreeAndSkipsUnsafePaths(t *testing.T) {
	data := makeZip(t, map[string]string{
		"docs/readme.md":       "hello",
		"docs/images/logo.png": "png",
		"empty/":               "",
		"../evil.txt":          "nope",
		"/absolute.txt":        "nope",
	})
	structure, err := ParseZip(context.Background(), bytes.NewReader(data), int64(len(data)), DefaultLimits())
	if err != nil {
		t.Fatalf("ParseZip() error = %v", err)
	}
	if structure.FileCount != 2 || structure.FolderCount != 3 {
		t.Fatalf("counts = files %d folders %d", structure.FileCount, structure.FolderCount)
	}
	paths := make([]string, 0, len(structure.Entries))
	for _, entry := range structure.Entries {
		paths = append(paths, entry.Path)
	}
	for _, want := range []string{"docs", "docs/images", "docs/readme.md", "docs/images/logo.png", "empty"} {
		found := false
		for _, path := range paths {
			if path == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %q in %v", want, paths)
		}
	}
	for _, entry := range structure.Entries {
		if strings.Contains(entry.Path, "evil") || strings.Contains(entry.Path, "absolute") {
			t.Fatalf("unsafe path was accepted: %+v", entry)
		}
	}
	text := TreeText("test.zip", structure, 1<<20)
	for _, needle := range []string{
		"Archive: test.zip",
		"3 folders, 2 files",
		"docs/",
		"  images/",
		"    logo.png",
		"  readme.md",
		"empty/",
	} {
		if !strings.Contains(text, needle) {
			t.Fatalf("TreeText missing %q:\n%s", needle, text)
		}
	}
}

func TestParseZipLimitsAndErrors(t *testing.T) {
	data := makeZip(t, map[string]string{
		"a/1.txt": "1",
		"a/2.txt": "2",
		"b/3.txt": "3",
	})
	structure, err := ParseZip(context.Background(), bytes.NewReader(data), int64(len(data)), Limits{MaxEntries: 2})
	if err != nil {
		t.Fatalf("ParseZip() error = %v", err)
	}
	if !structure.Truncated {
		t.Fatal("expected truncated structure")
	}
	if len(structure.Entries) > 2 {
		t.Fatalf("entries = %d, want <= 2", len(structure.Entries))
	}

	empty := makeZip(t, nil)
	if _, err := ParseZip(context.Background(), bytes.NewReader(empty), int64(len(empty)), DefaultLimits()); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty zip error = %v, want ErrEmpty", err)
	}
	if _, err := ParseZip(context.Background(), bytes.NewReader([]byte("not a zip")), 9, DefaultLimits()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid zip error = %v, want ErrInvalid", err)
	}
}

func TestTreeTextTruncatesLongListings(t *testing.T) {
	data := makeZip(t, map[string]string{
		"a.txt": "1",
		"b.txt": "2",
		"c.txt": "3",
	})
	structure, err := ParseZip(context.Background(), bytes.NewReader(data), int64(len(data)), DefaultLimits())
	if err != nil {
		t.Fatalf("ParseZip() error = %v", err)
	}
	text := TreeText("test.zip", structure, 100)
	if !strings.Contains(text, "more entries omitted") {
		t.Fatalf("expected truncation marker:\n%s", text)
	}
}

type rangeOnlyStorage struct {
	storage.Storage
	data []byte
}

func (s *rangeOnlyStorage) Get(context.Context, string) ([]byte, error) {
	panic("full object download must not be used for archive parsing")
}

func (s *rangeOnlyStorage) OpenReaderAt(context.Context, string) (io.ReaderAt, int64, error) {
	return bytes.NewReader(s.data), int64(len(s.data)), nil
}

func TestStructureUsesRandomAccessReader(t *testing.T) {
	data := makeZip(t, map[string]string{"docs/a.txt": "a"})
	service := NewService(&rangeOnlyStorage{data: data})
	structure, err := service.Structure(context.Background(), "blobs/key.zip")
	if err != nil {
		t.Fatalf("Structure() error = %v", err)
	}
	if structure.FileCount != 1 || structure.FolderCount != 1 {
		t.Fatalf("structure = %+v", structure)
	}
}

func TestIsZipFile(t *testing.T) {
	if !IsZipFile("bundle.ZIP", "") || !IsZipFile("bundle.bin", "application/zip") {
		t.Fatal("expected zip detection")
	}
	if IsZipFile("bundle.tar", "application/x-tar") {
		t.Fatal("tar should not be treated as zip")
	}
}

var _ storage.Storage = (*rangeOnlyStorage)(nil)
