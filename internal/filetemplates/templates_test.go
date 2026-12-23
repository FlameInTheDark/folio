package filetemplates

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestRenderFormats(t *testing.T) {
	formats := []string{"text", "docx", "xlsx", "pptx", "odt", "ods", "odp"}
	for _, format := range formats {
		t.Run(format, func(t *testing.T) {
			data, mimeType, err := Render(format)
			if err != nil {
				t.Fatalf("render %s: %v", format, err)
			}
			if mimeType == "" {
				t.Fatal("expected mime type")
			}
			if format == "text" {
				if len(data) != 0 {
					t.Fatalf("text template should be empty, got %d bytes", len(data))
				}
				return
			}
			zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatalf("invalid zip for %s: %v", format, err)
			}
			if len(zr.File) == 0 {
				t.Fatalf("empty archive for %s", format)
			}
			if format == "odt" || format == "ods" || format == "odp" {
				if zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
					t.Fatalf("ODF mimetype must be first and uncompressed: %+v", zr.File[0])
				}
			}
		})
	}
}

func TestRenderRejectsUnknownFormat(t *testing.T) {
	if _, _, err := Render("exe"); err == nil {
		t.Fatal("expected unsupported format error")
	}
}
