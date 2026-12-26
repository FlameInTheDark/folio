package ingest

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func zipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractOfficeChunksXLSX(t *testing.T) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetCellValue("Sheet1", "A1", "Quarterly report"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Sheet1", "B2", "Revenue"); err != nil {
		t.Fatal(err)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := extractOfficeChunks("report.xlsx", "", buf.Bytes(), defaultProfileConfig)
	if err != nil {
		t.Fatalf("extract xlsx: %v", err)
	}
	joined := chunkText(chunks)
	if !strings.Contains(joined, "Quarterly report") || !strings.Contains(joined, "Revenue") {
		t.Fatalf("unexpected xlsx text: %q", joined)
	}
}

func TestExtractOfficeChunksDocxAndPptx(t *testing.T) {
	docx := zipBytes(t, map[string]string{
		"word/document.xml": `<?xml version="1.0"?><w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Hello docx world</w:t></w:r></w:p><w:p><w:r><w:t>Second paragraph</w:t></w:r></w:p></w:body></w:document>`,
	})
	chunks, err := extractOfficeChunks("letter.docx", "", docx, defaultProfileConfig)
	if err != nil {
		t.Fatalf("extract docx: %v", err)
	}
	joined := chunkText(chunks)
	if !strings.Contains(joined, "Hello docx world") || !strings.Contains(joined, "Second paragraph") {
		t.Fatalf("unexpected docx text: %q", joined)
	}

	pptx := zipBytes(t, map[string]string{
		"ppt/slides/slide1.xml": `<p:sld xmlns:p="p" xmlns:a="a"><p:cSld><a:p><a:r><a:t>Slide one title</a:t></a:r></a:p></p:cSld></p:sld>`,
		"ppt/slides/slide2.xml": `<p:sld xmlns:p="p" xmlns:a="a"><p:cSld><a:p><a:r><a:t>Slide two content</a:t></a:r></a:p></p:cSld></p:sld>`,
	})
	chunks, err = extractOfficeChunks("deck.pptx", "", pptx, defaultProfileConfig)
	if err != nil {
		t.Fatalf("extract pptx: %v", err)
	}
	joined = chunkText(chunks)
	if !strings.Contains(joined, "Slide one title") || !strings.Contains(joined, "Slide two content") {
		t.Fatalf("unexpected pptx text: %q", joined)
	}
}

func TestExtractOfficeChunksODF(t *testing.T) {
	odt := zipBytes(t, map[string]string{
		"content.xml": `<office:document-content xmlns:office="o" xmlns:text="t"><office:body><office:text><text:p>Open document text</text:p><text:p>Second line</text:p></office:text></office:body></office:document-content>`,
	})
	chunks, err := extractOfficeChunks("notes.odt", "", odt, defaultProfileConfig)
	if err != nil {
		t.Fatalf("extract odt: %v", err)
	}
	joined := chunkText(chunks)
	if !strings.Contains(joined, "Open document text") || !strings.Contains(joined, "Second line") {
		t.Fatalf("unexpected odt text: %q", joined)
	}
}

func TestCombineDescriptions(t *testing.T) {
	got := combineDescriptions("my note", "ai note", true)
	if !strings.Contains(got, "User description: my note") || !strings.Contains(got, "AI description: ai note") {
		t.Fatalf("unexpected combined description: %q", got)
	}
	got = combineDescriptions("my note", "ai note", false)
	if strings.Contains(got, "AI description") {
		t.Fatalf("AI description should be excluded: %q", got)
	}
}

func chunkText(chunks []pendingChunk) string {
	parts := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		parts = append(parts, chunk.Content)
	}
	return strings.Join(parts, "\n")
}
