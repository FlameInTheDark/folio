package ingest

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/FlameInTheDark/folio/internal/llm"
	"github.com/xuri/excelize/v2"
)

var officeExtensions = map[string]string{
	"docx": "word",
	"xlsx": "excel",
	"pptx": "powerpoint",
	"odt":  "odf",
	"ods":  "odf",
	"odp":  "odf",
}

func isOfficeFile(name, mimeType string) bool {
	_ = mimeType
	ext := strings.ToLower(strings.TrimPrefix(extensionOf(name), "."))
	_, ok := officeExtensions[ext]
	return ok
}

func extensionOf(name string) string {
	if index := strings.LastIndex(name, "."); index >= 0 {
		return name[index:]
	}
	return ""
}

func extractOfficeChunks(name, mimeType string, data []byte, cfg ProfileConfig) ([]pendingChunk, error) {
	ext := strings.ToLower(strings.TrimPrefix(extensionOf(name), "."))
	kind, ok := officeExtensions[ext]
	if !ok {
		return nil, errUnsupported
	}
	var chunks []pendingChunk
	var err error
	switch kind {
	case "excel":
		chunks, err = extractXLSXChunks(name, mimeType, data, cfg)
	default:
		chunks, err = extractXMLOfficeChunks(name, mimeType, ext, data, cfg)
	}
	if err != nil {
		return nil, err
	}
	if len(chunks) == 0 {
		return nil, errEmpty
	}
	return chunks, nil
}

func extractXLSXChunks(name, mimeType string, data []byte, cfg ProfileConfig) ([]pendingChunk, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	chunks := make([]pendingChunk, 0, 4)
	remainingText := cfg.MaxTextBytes
	if remainingText <= 0 {
		remainingText = defaultProfileConfig.MaxTextBytes
	}
	const maxRows = 10000
	const maxCols = 200
	sheets := f.GetSheetList()
	for sheetIndex, sheet := range sheets {
		if remainingText <= 0 {
			break
		}
		rows, err := f.Rows(sheet)
		if err != nil {
			continue
		}
		var b strings.Builder
		rowCount := 0
		for rows.Next() && rowCount < maxRows && remainingText > 0 {
			rowCount++
			cols, err := rows.Columns()
			if err != nil {
				continue
			}
			if len(cols) > maxCols {
				cols = cols[:maxCols]
			}
			line := strings.TrimRight(strings.Join(cols, "\t"), "\t")
			if strings.TrimSpace(line) == "" {
				continue
			}
			if int64(b.Len()+len(line)+1) > remainingText {
				allowed := int(remainingText) - b.Len() - 1
				if allowed > 0 {
					b.WriteString(line[:allowed])
				}
				remainingText = 0
				break
			}
			b.WriteString(line)
			b.WriteString("\n")
		}
		_ = rows.Close()
		content := strings.TrimSpace(b.String())
		if content == "" {
			continue
		}
		remainingText -= int64(len(content))
		full := fmt.Sprintf("[Sheet: %s]\n%s", sheet, content)
		page := int32(sheetIndex + 1)
		for _, part := range splitText(full, cfg.ChunkSize, cfg.ChunkOverlap) {
			pageCopy := page
			chunks = append(chunks, pendingChunk{
				Input:       llm.EmbedInput{Text: fmt.Sprintf("title: %s | text: %s", name, part.text)},
				Source:      "office_xlsx",
				Page:        &pageCopy,
				StartOffset: part.start,
				EndOffset:   part.end,
				Content:     part.text,
				HashContent: []byte(part.text),
			})
		}
	}
	return chunks, nil
}

func extractXMLOfficeChunks(name, mimeType, ext string, data []byte, cfg ProfileConfig) ([]pendingChunk, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	byName := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		byName[strings.ToLower(f.Name)] = f
	}
	chunks := make([]pendingChunk, 0, 8)
	remainingText := cfg.MaxTextBytes
	if remainingText <= 0 {
		remainingText = defaultProfileConfig.MaxTextBytes
	}

	switch ext {
	case "docx":
		content, media, err := extractDocxXML(byName)
		if err != nil {
			return nil, err
		}
		chunks = appendTextChunks(chunks, name, "office_docx", content, nil, cfg, &remainingText)
		chunks = appendOfficeMediaChunks(chunks, name, "office_docx_image", media, cfg)
	case "pptx":
		slides, media, err := extractPptxXML(byName)
		if err != nil {
			return nil, err
		}
		for i, slide := range slides {
			page := int32(i + 1)
			content := fmt.Sprintf("[Slide %d]\n%s", i+1, slide)
			chunks = appendTextChunks(chunks, name, "office_pptx", content, &page, cfg, &remainingText)
		}
		chunks = appendOfficeMediaChunks(chunks, name, "office_pptx_image", media, cfg)
	case "odt", "ods", "odp":
		content, media, err := extractODFXML(byName, ext)
		if err != nil {
			return nil, err
		}
		chunks = appendTextChunks(chunks, name, "office_"+ext, content, nil, cfg, &remainingText)
		chunks = appendOfficeMediaChunks(chunks, name, "office_"+ext+"_image", media, cfg)
	default:
		return nil, errUnsupported
	}
	return chunks, nil
}

func appendTextChunks(chunks []pendingChunk, name, source, content string, page *int32, cfg ProfileConfig, remaining *int64) []pendingChunk {
	content = strings.TrimSpace(strings.ToValidUTF8(content, ""))
	if content == "" || *remaining <= 0 {
		return chunks
	}
	if int64(len(content)) > *remaining {
		content = content[:*remaining]
	}
	content = strings.TrimSpace(content)
	*remaining -= int64(len(content))
	if content == "" {
		return chunks
	}
	for _, part := range splitText(content, cfg.ChunkSize, cfg.ChunkOverlap) {
		var pageCopy *int32
		if page != nil {
			p := *page
			pageCopy = &p
		}
		chunks = append(chunks, pendingChunk{
			Input:       llm.EmbedInput{Text: fmt.Sprintf("title: %s | text: %s", name, part.text)},
			Source:      source,
			Page:        pageCopy,
			StartOffset: part.start,
			EndOffset:   part.end,
			Content:     part.text,
			HashContent: []byte(part.text),
		})
	}
	return chunks
}

func appendOfficeMediaChunks(chunks []pendingChunk, name, source string, media [][]byte, cfg ProfileConfig) []pendingChunk {
	maxImages := 8
	if len(media) > maxImages {
		media = media[:maxImages]
	}
	for _, img := range media {
		if len(img) == 0 || int64(len(img)) > cfg.MaxMediaBytes {
			continue
		}
		text := fmt.Sprintf("title: %s | text: image", name)
		chunks = append(chunks, pendingChunk{
			Input:       llm.EmbedInput{Text: text, MediaKind: "image", Media: img},
			Source:      source,
			Content:     text,
			HashContent: img,
		})
	}
	return chunks
}

func extractDocxXML(files map[string]*zip.File) (string, [][]byte, error) {
	targets := []string{"word/document.xml"}
	for _, name := range []string{"word/header1.xml", "word/footer1.xml", "word/footnotes.xml", "word/endnotes.xml"} {
		if _, ok := files[name]; ok {
			targets = append(targets, name)
		}
	}
	var out strings.Builder
	for _, target := range targets {
		f := files[target]
		if f == nil {
			continue
		}
		text, err := extractOOXMLText(f, false)
		if err != nil {
			return "", nil, err
		}
		if strings.TrimSpace(text) != "" {
			out.WriteString(text)
			out.WriteString("\n")
		}
	}
	return out.String(), officeZipMedia(files, "word/media/"), nil
}

func extractPptxXML(files map[string]*zip.File) ([]string, [][]byte, error) {
	type slideFile struct {
		index int
		name  string
		file  *zip.File
	}
	var slides []slideFile
	for name, f := range files {
		if !strings.HasPrefix(name, "ppt/slides/slide") || !strings.HasSuffix(name, ".xml") {
			continue
		}
		base := strings.TrimSuffix(strings.TrimPrefix(name, "ppt/slides/slide"), ".xml")
		index, err := strconv.Atoi(base)
		if err != nil {
			continue
		}
		slides = append(slides, slideFile{index: index, name: name, file: f})
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].index < slides[j].index })
	result := make([]string, 0, len(slides))
	for _, slide := range slides {
		text, err := extractOOXMLText(slide.file, true)
		if err != nil {
			return nil, nil, err
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		result = append(result, strings.TrimSpace(text))
	}
	return result, officeZipMedia(files, "ppt/media/"), nil
}

func extractOOXMLText(f *zip.File, spaces bool) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	decoder := xml.NewDecoder(rc)
	var out strings.Builder
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "tab":
				out.WriteByte('\t')
			case "br", "cr":
				out.WriteByte('\n')
			}
		case xml.EndElement:
			switch strings.ToLower(t.Name.Local) {
			case "p":
				out.WriteByte('\n')
			case "tr":
				out.WriteByte('\n')
			case "tc":
				out.WriteByte('\t')
			}
		case xml.CharData:
			value := string(t)
			if spaces || strings.TrimSpace(value) != "" {
				out.WriteString(value)
			}
		}
	}
	return out.String(), nil
}

func extractODFXML(files map[string]*zip.File, ext string) (string, [][]byte, error) {
	f := files["content.xml"]
	if f == nil {
		return "", nil, errEmpty
	}
	rc, err := f.Open()
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = rc.Close() }()
	decoder := xml.NewDecoder(rc)
	var out strings.Builder
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, err
		}
		switch t := token.(type) {
		case xml.StartElement:
			local := strings.ToLower(t.Name.Local)
			if local == "tab" {
				out.WriteByte('\t')
			}
			if local == "line-break" {
				out.WriteByte('\n')
			}
		case xml.EndElement:
			local := strings.ToLower(t.Name.Local)
			switch local {
			case "p", "h", "table-row":
				out.WriteByte('\n')
			case "table-cell":
				out.WriteByte('\t')
			case "page":
				out.WriteString("\n\n")
			}
		case xml.CharData:
			out.Write(t)
		}
	}
	text := strings.ToValidUTF8(out.String(), "")
	text = strings.Map(func(r rune) rune {
		if r == '\u00a0' {
			return ' '
		}
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text)
	return text, officeZipMedia(files, ""), nil
}

func officeZipMedia(files map[string]*zip.File, prefix string) [][]byte {
	names := make([]string, 0)
	for name := range files {
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		if prefix == "" && !strings.HasPrefix(name, "pictures/") && !strings.HasPrefix(name, "media/") {
			continue
		}
		lower := strings.ToLower(name)
		if !strings.HasSuffix(lower, ".jpg") && !strings.HasSuffix(lower, ".jpeg") &&
			!strings.HasSuffix(lower, ".png") && !strings.HasSuffix(lower, ".webp") &&
			!strings.HasSuffix(lower, ".gif") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	media := make([][]byte, 0, min(len(names), 8))
	for _, name := range names {
		if len(media) >= 8 {
			break
		}
		rc, err := files[name].Open()
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, 20<<20))
		_ = rc.Close()
		if err != nil || len(data) == 0 {
			continue
		}
		media = append(media, data)
	}
	return media
}
