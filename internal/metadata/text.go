package metadata

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const maxTextBytes = 4 << 20
const maxDelimitedRows = 10000

func (e *Extractor) extractText(path, name, mimeType string) (*TextInfo, error) {
	info, data, err := readTextSample(path, name, mimeType)
	if err != nil {
		return nil, err
	}
	ext := extensionOf(name)
	if ext == "svg" || normalizeMIME(mimeType) == "image/svg+xml" {
		info.SVG = parseSVGInfo(data)
	}
	return info, nil
}

func readTextSample(path, name, mimeType string) (*TextInfo, []byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxTextBytes+1))
	if err != nil {
		return nil, nil, err
	}
	truncated := len(data) > maxTextBytes
	if truncated {
		data = data[:maxTextBytes]
	}
	info := &TextInfo{
		AnalyzedBytes: int64(len(data)),
		Truncated:     truncated,
	}
	text, encoding, hasBOM := decodeTextSample(data)
	info.Encoding = encoding
	info.HasBOM = hasBOM
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if len(normalized) > 0 {
		lines := strings.Split(normalized, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" && strings.HasSuffix(normalized, "\n") {
			lines = lines[:len(lines)-1]
		}
		info.LineCount = len(lines)
		for _, line := range lines {
			if strings.TrimSpace(line) != "" {
				info.NonEmptyLines++
			}
			if length := utf8.RuneCountInString(line); length > info.MaxLineLength {
				info.MaxLineLength = length
			}
		}
	}
	info.WordCount = len(strings.Fields(normalized))
	info.CharacterCount = utf8.RuneCountInString(normalized)

	analysisData := []byte(text)
	ext := extensionOf(name)
	normalizedMIME := normalizeMIME(mimeType)
	if ext == "json" || normalizedMIME == "application/json" || strings.HasSuffix(normalizedMIME, "+json") {
		info.JSON = analyzeJSON(analysisData, truncated)
	}
	if ext == "csv" || ext == "tsv" || normalizedMIME == "text/csv" || normalizedMIME == "text/tab-separated-values" {
		delimiter := ','
		if ext == "tsv" || normalizedMIME == "text/tab-separated-values" {
			delimiter = '\t'
		}
		info.Delimited = analyzeDelimited(analysisData, delimiter, truncated)
	}
	_ = name
	return info, data, nil
}

func decodeTextSample(data []byte) (string, string, bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return string(data[3:]), "UTF-8 with BOM", true
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE, 0x00, 0x00}):
		return decodeUTF32(data[4:], true), "UTF-32 LE with BOM", true
	case bytes.HasPrefix(data, []byte{0x00, 0x00, 0xFE, 0xFF}):
		return decodeUTF32(data[4:], false), "UTF-32 BE with BOM", true
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		return decodeUTF16(data[2:], true), "UTF-16 LE with BOM", true
	case bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		return decodeUTF16(data[2:], false), "UTF-16 BE with BOM", true
	case utf8.Valid(data):
		if isASCII(data) {
			return string(data), "ASCII / UTF-8", false
		}
		return string(data), "UTF-8", false
	default:
		return strings.ToValidUTF8(string(data), "\uFFFD"), "Non-UTF-8", false
	}
}

func isASCII(data []byte) bool {
	for _, b := range data {
		if b >= 0x80 {
			return false
		}
	}
	return true
}

func decodeUTF16(data []byte, littleEndian bool) string {
	if len(data)%2 != 0 {
		data = data[:len(data)-1]
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		if littleEndian {
			units[i] = binary.LittleEndian.Uint16(data[i*2:])
		} else {
			units[i] = binary.BigEndian.Uint16(data[i*2:])
		}
	}
	return string(utf16.Decode(units))
}

func decodeUTF32(data []byte, littleEndian bool) string {
	if len(data)%4 != 0 {
		data = data[:len(data)-len(data)%4]
	}
	var builder strings.Builder
	for i := 0; i+4 <= len(data); i += 4 {
		var code uint32
		if littleEndian {
			code = binary.LittleEndian.Uint32(data[i:])
		} else {
			code = binary.BigEndian.Uint32(data[i:])
		}
		if code > utf8.MaxRune || (code >= 0xD800 && code <= 0xDFFF) {
			builder.WriteRune(utf8.RuneError)
			continue
		}
		builder.WriteRune(rune(code))
	}
	return builder.String()
}

func analyzeJSON(data []byte, truncated bool) *JSONInfo {
	if truncated {
		return nil
	}
	raw := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !json.Valid(raw) {
		return &JSONInfo{Valid: false}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return &JSONInfo{Valid: false}
	}
	info := &JSONInfo{Valid: true}
	switch typed := value.(type) {
	case map[string]any:
		info.RootType = "object"
		info.TopLevelKeys = len(typed)
	case []any:
		info.RootType = "array"
		info.TopLevelItems = len(typed)
	case string:
		info.RootType = "string"
	case json.Number, float64, int64:
		info.RootType = "number"
	case bool:
		info.RootType = "boolean"
	case nil:
		info.RootType = "null"
	}
	return info
}

func analyzeDelimited(data []byte, delimiter rune, truncated bool) *DelimitedInfo {
	info := &DelimitedInfo{Delimiter: string(delimiter), Truncated: truncated}
	raw := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	reader := csv.NewReader(bufio.NewReader(bytes.NewReader(raw)))
	reader.Comma = delimiter
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.ReuseRecord = true
	limit := maxDelimitedRows
	if truncated && limit > 1000 {
		limit = 1000
	}
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if parseErr, ok := err.(*csv.ParseError); ok {
				info.ParseError = cleanText(parseErr.Err.Error(), 200)
			} else {
				info.ParseError = cleanText(err.Error(), 200)
			}
			break
		}
		if info.RowCount == 0 {
			info.Header = make([]string, 0, minInt(len(record), 50))
			for i, column := range record {
				if i >= 50 {
					break
				}
				info.Header = append(info.Header, cleanText(column, 120))
			}
		}
		info.RowCount++
		if len(record) > info.ColumnCount {
			info.ColumnCount = len(record)
		}
		if info.RowCount >= limit {
			info.Truncated = true
			break
		}
	}
	return info
}

func parseSVGInfo(data []byte) *SVGInfo {
	info := &SVGInfo{}
	dec := xml.NewDecoder(bytes.NewReader(data))
	capture := ""
	var text strings.Builder
	for {
		token, err := dec.Token()
		if err != nil {
			break
		}
		switch typed := token.(type) {
		case xml.StartElement:
			info.ElementCount++
			if info.ElementCount >= 100000 {
				return info
			}
			local := typed.Name.Local
			if local == "svg" && info.Width == "" && info.Height == "" && info.ViewBox == "" {
				for _, attr := range typed.Attr {
					switch attr.Name.Local {
					case "width":
						info.Width = cleanText(attr.Value, 60)
					case "height":
						info.Height = cleanText(attr.Value, 60)
					case "viewBox":
						info.ViewBox = cleanText(attr.Value, 120)
					}
				}
			}
			if local == "script" {
				info.HasScript = true
			}
			if local == "title" && info.Title == "" {
				capture = local
				text.Reset()
			}
			if local == "desc" && info.Description == "" {
				capture = local
				text.Reset()
			}
		case xml.CharData:
			if capture != "" {
				text.Write(typed)
			}
		case xml.EndElement:
			if capture != "" && typed.Name.Local == capture {
				value := cleanText(text.String(), 500)
				if capture == "title" && info.Title == "" {
					info.Title = value
				}
				if capture == "desc" && info.Description == "" {
					info.Description = value
				}
				capture = ""
			}
		}
	}
	return info
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
