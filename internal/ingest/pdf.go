package ingest

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/FlameInTheDark/folio/internal/llm"
	pdflib "github.com/ledongthuc/pdf"
	"github.com/pkg/errors"
)

const (
	pdfMinPageTextRunes = 20
	pdfRenderScaleTo    = "1024"
)

func extractPDFChunks(ctx context.Context, name string, data []byte, cfg ProfileConfig, processMedia bool) ([]pendingChunk, error) {
	pageCount := 0
	textPages := []string{}
	libPages, libCount, libErr := extractPDFTextPages(data)
	if libErr == nil {
		pageCount = libCount
		textPages = libPages
	}
	if libErr != nil || usefulTextRunes(textPages) == 0 {
		if fallbackPages, fallbackCount, fallbackErr := extractPDFTextPagesPoppler(ctx, data); fallbackErr == nil {
			if libErr != nil || usefulTextRunes(fallbackPages) > usefulTextRunes(textPages) {
				textPages = fallbackPages
				if fallbackCount > 0 {
					pageCount = fallbackCount
				}
			}
		}
	}
	if pageCount == 0 {
		pageCount = probePDFPages(ctx, data)
	}

	chunks := []pendingChunk{}
	blankPages := []int{}
	totalPages := pageCount
	if totalPages == 0 {
		totalPages = len(textPages)
	}
	for pageNo := 1; pageNo <= totalPages; pageNo++ {
		rawPage := ""
		if pageNo-1 < len(textPages) {
			rawPage = textPages[pageNo-1]
		}
		text := normalizePDFPageText(rawPage)
		if countNonSpaceRunes(text) < pdfMinPageTextRunes {
			blankPages = append(blankPages, pageNo)
			continue
		}
		page32 := int32(pageNo)
		for _, part := range splitText(text, cfg.ChunkSize, cfg.ChunkOverlap) {
			inputText := fmt.Sprintf("title: %s | text: %s", name, part.text)
			page := page32
			chunks = append(chunks, pendingChunk{
				Input:       llm.EmbedInput{Text: inputText},
				Source:      "pdf_text",
				Page:        &page,
				StartOffset: part.start,
				EndOffset:   part.end,
				Content:     part.text,
				HashContent: []byte(part.text),
			})
		}
	}

	if pageCount == 0 && len(textPages) == 0 {
		maxPages := max(1, cfg.PDFPages)
		for pageNo := 1; pageNo <= maxPages; pageNo++ {
			blankPages = append(blankPages, pageNo)
		}
	}

	maxRender := max(1, cfg.PDFPages)
	if !processMedia {
		blankPages = nil
	}
	if len(blankPages) > maxRender {
		blankPages = blankPages[:maxRender]
	}
	var lastRenderErr error
	for _, pageNo := range blankPages {
		if pageCount > 0 && pageNo > pageCount {
			continue
		}
		image, err := renderPDFPage(ctx, data, pageNo)
		if err != nil {
			lastRenderErr = err
			if pageCount == 0 {
				break
			}
			continue
		}
		page := int32(pageNo)
		text := fmt.Sprintf("title: %s | text: page %d", name, pageNo)
		chunks = append(chunks, pendingChunk{
			Input:       llm.EmbedInput{Text: text, MediaKind: "image", Media: image},
			Source:      "pdf_page",
			Page:        &page,
			Content:     text,
			HashContent: image,
		})
	}

	if len(chunks) == 0 {
		if lastRenderErr != nil {
			return nil, errors.Wrap(lastRenderErr, "unable to extract pdf text or render pages")
		}
		if libErr != nil {
			return nil, errors.Wrap(libErr, "unable to extract pdf text")
		}
		return nil, errEmpty
	}
	return chunks, nil
}

func extractPDFTextPages(data []byte) (pages []string, pageCount int, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			pages = nil
			pageCount = 0
			err = fmt.Errorf("malformed pdf: %v", recovered)
		}
	}()
	reader, err := pdflib.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, 0, err
	}
	pageCount = reader.NumPage()
	if pageCount <= 0 {
		return nil, 0, errors.New("pdf has no pages")
	}
	pages = make([]string, 0, pageCount)
	for pageNo := 1; pageNo <= pageCount; pageNo++ {
		page := reader.Page(pageNo)
		if page.V.IsNull() {
			pages = append(pages, "")
			continue
		}
		text, pageErr := page.GetPlainText(nil)
		if pageErr != nil {
			pages = append(pages, "")
			continue
		}
		pages = append(pages, text)
	}
	return pages, pageCount, nil
}

func extractPDFTextPagesPoppler(ctx context.Context, data []byte) ([]string, int, error) {
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		message := ""
		if exitErr, ok := err.(*exec.ExitError); ok {
			message = strings.TrimSpace(string(exitErr.Stderr))
		}
		if len(message) > 300 {
			message = message[:300]
		}
		return nil, 0, errors.Wrapf(err, "pdftotext failed: %s", message)
	}
	rawPages := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\f")
	if len(rawPages) > 0 && strings.TrimSpace(rawPages[len(rawPages)-1]) == "" {
		rawPages = rawPages[:len(rawPages)-1]
	}
	pageCount := len(rawPages)
	if pageCount == 0 {
		return nil, 0, errEmpty
	}
	return rawPages, pageCount, nil
}

func normalizePDFPageText(value string) string {
	value = strings.ReplaceAll(value, "\x00", "")
	value = strings.ReplaceAll(value, "\r", "")
	return strings.TrimSpace(value)
}

func usefulTextRunes(pages []string) int {
	total := 0
	for _, page := range pages {
		text := normalizePDFPageText(page)
		if countNonSpaceRunes(text) >= pdfMinPageTextRunes {
			total += countNonSpaceRunes(text)
		}
	}
	return total
}

func probePDFPages(ctx context.Context, data []byte) int {
	cmd := exec.CommandContext(ctx, "pdfinfo", "-")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.HasPrefix(line, "Pages:") {
			continue
		}
		value, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "Pages:")))
		if err == nil && value > 0 {
			return value
		}
	}
	return 0
}

func renderPDFPage(ctx context.Context, data []byte, page int) ([]byte, error) {
	dir, err := os.MkdirTemp("/dev/shm", "folio-pdf-*")
	if err != nil {
		dir, err = os.MkdirTemp("", "folio-pdf-*")
		if err != nil {
			return nil, errors.Wrap(err, "unable to create pdf render directory")
		}
	}
	defer func() { _ = os.RemoveAll(dir) }()
	prefix := filepath.Join(dir, fmt.Sprintf("render-%d", page))
	cmd := exec.CommandContext(ctx, "pdftoppm",
		"-jpeg",
		"-f", strconv.Itoa(page),
		"-l", strconv.Itoa(page),
		"-scale-to", pdfRenderScaleTo,
		"-singlefile",
		"-",
		prefix,
	)
	cmd.Stdin = bytes.NewReader(data)
	if output, err := cmd.CombinedOutput(); err != nil {
		message := strings.TrimSpace(string(output))
		if len(message) > 400 {
			message = message[:400]
		}
		return nil, errors.Wrapf(err, "pdftoppm failed: %s", message)
	}
	image, err := os.ReadFile(prefix + ".jpg")
	if err != nil {
		return nil, errors.Wrap(err, "unable to read rendered pdf page")
	}
	if len(image) == 0 {
		return nil, errors.New("rendered pdf page is empty")
	}
	return image, nil
}

func countNonSpaceRunes(value string) int {
	count := 0
	for _, r := range value {
		if !unicode.IsSpace(r) {
			count++
		}
	}
	return count
}
