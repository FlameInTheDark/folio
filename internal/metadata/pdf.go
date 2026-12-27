package metadata

import (
	"context"
	"strconv"
	"strings"
)

func (e *Extractor) runPDFInfo(ctx context.Context, path string) (map[string]string, error) {
	data, err := runLimitedCommand(ctx, e.cfg.PDFTimeout, e.cfg.ToolOutputBytes, []string{"LC_ALL=C", "LANG=C"}, e.cfg.PDFInfoPath, path)
	if err != nil {
		return nil, err
	}
	return parsePDFInfoOutput(string(data)), nil
}

func parsePDFInfoOutput(output string) map[string]string {
	values := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		index := strings.IndexByte(line, ':')
		if index <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:index])
		value := strings.TrimSpace(line[index+1:])
		if key != "" {
			values[key] = value
		}
	}
	return values
}

type pdfFontSummary struct {
	Fonts    []PDFFont
	Total    int
	Embedded int
	Subset   int
	Unicode  int
}

func (e *Extractor) runPDFFonts(ctx context.Context, path string) (*pdfFontSummary, error) {
	data, err := runLimitedCommand(ctx, e.cfg.PDFTimeout, e.cfg.ToolOutputBytes, []string{"LC_ALL=C", "LANG=C"}, e.cfg.PDFFontsPath, path)
	if err != nil {
		return nil, err
	}
	return parsePDFFontsOutput(string(data)), nil
}

func parsePDFFontsOutput(output string) *pdfFontSummary {
	summary := &pdfFontSummary{}
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	var columns []int
	separatorIndex := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "---") && strings.Contains(trimmed, " ") {
			columns = dashColumns(line)
			separatorIndex = i
			break
		}
	}
	if separatorIndex < 0 {
		return summary
	}
	for _, line := range lines[separatorIndex+1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		summary.Total++
		font := PDFFont{}
		if len(columns) >= 6 {
			font.Name = columnValue(line, columns, 0)
			font.Type = columnValue(line, columns, 1)
			font.Encoding = columnValue(line, columns, 2)
			font.Embedded = parseYesNo(columnValue(line, columns, 3))
			font.Subset = parseYesNo(columnValue(line, columns, 4))
			font.Unicode = parseYesNo(columnValue(line, columns, 5))
		} else {
			fields := strings.Fields(line)
			if len(fields) < 6 {
				continue
			}
			n := len(fields)
			font.Embedded = parseYesNo(fields[n-5])
			font.Subset = parseYesNo(fields[n-4])
			font.Unicode = parseYesNo(fields[n-3])
			font.Name = fields[0]
		}
		if font.Embedded {
			summary.Embedded++
		}
		if font.Subset {
			summary.Subset++
		}
		if font.Unicode {
			summary.Unicode++
		}
		if len(summary.Fonts) < 150 {
			summary.Fonts = append(summary.Fonts, font)
		}
	}
	return summary
}

func dashColumns(line string) []int {
	var starts []int
	inDash := false
	for i := 0; i < len(line); i++ {
		if line[i] == '-' {
			if !inDash {
				starts = append(starts, i)
				inDash = true
			}
			continue
		}
		inDash = false
	}
	return starts
}

func columnValue(line string, columns []int, index int) string {
	if index < 0 || index >= len(columns) || columns[index] >= len(line) {
		return ""
	}
	start := columns[index]
	end := len(line)
	if index+1 < len(columns) && columns[index+1] < end {
		end = columns[index+1]
	}
	if end > len(line) {
		end = len(line)
	}
	if start >= end {
		return ""
	}
	return strings.TrimSpace(line[start:end])
}

func parseYesNo(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "yes", "true", "1":
		return true
	default:
		return false
	}
}

func (e *Extractor) runPDFImageCount(ctx context.Context, path string) (int, error) {
	data, err := runLimitedCommand(ctx, e.cfg.PDFTimeout, e.cfg.ToolOutputBytes, []string{"LC_ALL=C", "LANG=C"}, e.cfg.PDFImagesPath, "-list", path)
	if err != nil {
		return 0, err
	}
	return parsePDFImagesOutput(string(data)), nil
}

func parsePDFImagesOutput(output string) int {
	count := 0
	seenSeparator := false
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "---") {
			seenSeparator = true
			continue
		}
		if !seenSeparator {
			continue
		}
		count++
	}
	return count
}

func (e *Extractor) buildPDFInfo(ctx context.Context, tags map[string]map[string]any, path string, sizeBytes int64) (*PDFInfo, []string) {
	values, infoErr := e.runPDFInfo(ctx, path)
	notes := []string{}
	info := &PDFInfo{}
	if infoErr != nil {
		info.Error = toolNote("pdfinfo", infoErr)
		notes = appendUnique(notes, info.Error)
	} else {
		info.Version = values["PDF version"]
		info.PageCount = parseIntLoose(values["Pages"])
		info.PageSize = values["Page size"]
		info.PageWidthPoints, info.PageHeightPoints = parsePageSize(values["Page size"])
		info.PageRotation = parseIntLoose(values["Page rot"])
		info.Tagged = parseYesNo(values["Tagged"])
		info.UserProperties = parseYesNo(values["UserProperties"])
		info.Suspects = parseYesNo(values["Suspects"])
		info.HasForms = parseYesNo(values["Form"])
		info.HasJavaScript = parseYesNo(values["JavaScript"])
		info.Optimized = parseYesNo(values["Optimized"])
		info.Linearized = parseYesNo(values["Linearized"])
		info.FileSizeBytes = parseInt64Loose(values["File size"])
		if encrypted := values["Encrypted"]; encrypted != "" {
			lower := strings.ToLower(encrypted)
			info.Encrypted = strings.HasPrefix(lower, "yes")
			if info.Encrypted {
				details := strings.TrimSpace(encrypted[len("yes"):])
				info.EncryptionDetails = strings.TrimSpace(strings.Trim(details, "()"))
			}
		}
		info.Title = values["Title"]
		info.Subject = values["Subject"]
		info.Keywords = values["Keywords"]
		info.Author = values["Author"]
		info.Creator = values["Creator"]
		info.Producer = values["Producer"]
		info.CreationDate = values["CreationDate"]
		info.ModDate = values["ModDate"]
	}
	if info.FileSizeBytes <= 0 {
		info.FileSizeBytes = sizeBytes
	}

	if fonts, err := e.runPDFFonts(ctx, path); err != nil {
		notes = appendUnique(notes, toolNote("pdffonts", err))
	} else {
		info.FontCount = fonts.Total
		info.EmbeddedFontCount = fonts.Embedded
		info.SubsetFontCount = fonts.Subset
		info.UnicodeFontCount = fonts.Unicode
		if fonts.Total > fonts.Embedded {
			info.MissingFontCount = fonts.Total - fonts.Embedded
		}
		info.Fonts = fonts.Fonts
	}
	if count, err := e.runPDFImageCount(ctx, path); err != nil {
		notes = appendUnique(notes, toolNote("pdfimages", err))
	} else {
		info.ImageCount = count
	}

	// Fill gaps from ExifTool's PDF tags (useful when pdfinfo can't open a file).
	if info.Version == "" {
		info.Version = firstNonEmpty(lookupString(tags, "PDF", "PDFVersion"), lookupString(tags, "PDF", "Version"))
	}
	if info.PageCount == 0 {
		if count, ok := lookupInt(tags, "PDF", "PageCount", "Pages"); ok {
			info.PageCount = count
		}
	}
	if info.Title == "" {
		info.Title = lookupString(tags, "PDF", "Title")
	}
	if info.Subject == "" {
		info.Subject = lookupString(tags, "PDF", "Subject")
	}
	if info.Keywords == "" {
		info.Keywords = lookupString(tags, "PDF", "Keywords")
	}
	if info.Author == "" {
		info.Author = lookupString(tags, "PDF", "Author")
	}
	if info.Creator == "" {
		info.Creator = lookupString(tags, "PDF", "Creator")
	}
	if info.Producer == "" {
		info.Producer = lookupString(tags, "PDF", "Producer")
	}
	if info.CreationDate == "" {
		info.CreationDate = lookupString(tags, "PDF", "CreateDate", "CreationDate")
	}
	if info.ModDate == "" {
		info.ModDate = lookupString(tags, "PDF", "ModifyDate", "ModDate")
	}
	if !info.Linearized {
		if linearized, ok := lookupBool(tags, "PDF", "Linearized"); ok {
			info.Linearized = linearized
		}
	}
	if !info.Encrypted {
		if encrypted, ok := lookupBool(tags, "PDF", "Encrypted"); ok {
			info.Encrypted = encrypted
		}
	}
	return info, notes
}

func parseIntLoose(value string) int {
	fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(value), ",", ""))
	if len(fields) == 0 {
		return 0
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0
	}
	return n
}

func parseInt64Loose(value string) int64 {
	fields := strings.Fields(strings.ReplaceAll(strings.TrimSpace(value), ",", ""))
	if len(fields) == 0 {
		return 0
	}
	n, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func parsePageSize(value string) (float64, float64) {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) < 3 {
		return 0, 0
	}
	separator := strings.ToLower(fields[1])
	if separator != "x" && separator != "×" {
		return 0, 0
	}
	width, errW := strconv.ParseFloat(fields[0], 64)
	height, errH := strconv.ParseFloat(fields[2], 64)
	if errW != nil || errH != nil {
		return 0, 0
	}
	return round2(width), round2(height)
}

func appendUnique(values []string, value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
