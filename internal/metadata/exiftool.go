package metadata

import (
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"
)

type exifSummary struct {
	Tags      map[string]map[string]any
	Format    string
	MIME      string
	TagCount  int
	Truncated bool
	ValueCut  bool
}

func (e *Extractor) runExifTool(ctx context.Context, path string, fast bool) (*exifSummary, error) {
	args := []string{"-json", "-G0:1", "-a", "-s", "-n", "-struct"}
	if fast {
		args = append(args, "-fast")
	}
	args = append(args, path)
	data, err := runLimitedCommand(ctx, e.cfg.ExifToolTimeout, e.cfg.ToolOutputBytes, nil, e.cfg.ExifToolPath, args...)
	if err != nil {
		return nil, err
	}
	return parseExifToolJSON(data, e.cfg.MaxTags, e.cfg.MaxTagValueChars)
}

func parseExifToolJSON(data []byte, maxTags, maxValueChars int) (*exifSummary, error) {
	if maxTags <= 0 {
		maxTags = DefaultConfig().MaxTags
	}
	if maxValueChars <= 0 {
		maxValueChars = DefaultConfig().MaxTagValueChars
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var docs []map[string]any
	if err := dec.Decode(&docs); err != nil {
		return nil, err
	}
	summary := &exifSummary{Tags: map[string]map[string]any{}}
	if len(docs) == 0 || docs[0] == nil {
		return summary, nil
	}
	raw := docs[0]
	keys := make([]string, 0, len(raw))
	for key := range raw {
		if key == "SourceFile" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		group, tag, ok := splitExifKey(key)
		if !ok || skipExifTag(group, tag) {
			continue
		}
		if isBinaryTag(tag) {
			continue
		}
		if group == "File" && tag == "FileType" {
			summary.Format = strings.TrimSpace(valueString(raw[key]))
		}
		if group == "File" && tag == "MIMEType" {
			summary.MIME = strings.TrimSpace(valueString(raw[key]))
		}
		if summary.TagCount >= maxTags {
			summary.Truncated = true
			continue
		}
		cleaned, keep, cut := sanitizeValue(raw[key], tag, maxValueChars, 0)
		if cut {
			summary.ValueCut = true
		}
		if !keep {
			continue
		}
		if summary.Tags[group] == nil {
			summary.Tags[group] = map[string]any{}
		}
		summary.Tags[group][tag] = cleaned
		summary.TagCount++
	}
	// Keep deterministic rounding of float values and remove empty groups.
	for group, tags := range summary.Tags {
		if len(tags) == 0 {
			delete(summary.Tags, group)
		}
	}
	return summary, nil
}

func splitExifKey(key string) (string, string, bool) {
	index := strings.IndexByte(key, ':')
	if index <= 0 || index >= len(key)-1 {
		return "", "", false
	}
	return key[:index], key[index+1:], true
}

func skipExifTag(group, tag string) bool {
	switch group {
	case "System", "ExifTool":
		return true
	case "File":
		// System:* carries the temporary file name and directory used by the worker.
		if tag == "System" || strings.HasPrefix(tag, "System:") {
			return true
		}
	}
	return false
}

func isBinaryTag(tag string) bool {
	if index := strings.LastIndexByte(tag, ':'); index >= 0 {
		tag = tag[index+1:]
	}
	lower := strings.ToLower(strings.TrimSpace(tag))
	switch lower {
	case "thumbnail", "thumbnailimage", "previewimage", "jpgfromraw", "jpgfromraw2", "otherimage",
		"mpimage", "mpimage1", "mpimage2", "mpimage3", "mpimage4", "embeddedimage", "embeddedaudio",
		"coverart", "picture", "picturedata", "attachedpicture", "imagedata", "imagedatabinary",
		"binarydata", "profile", "iccprofile", "xmldata", "previewpcx", "previewpict", "previewwmf",
		"thumbnailtiff", "thumbnailimagebinary", "thumbnailoffset", "thumbnaillength", "otherimagebinary",
		"picturebinary", "imagebinary", "previewimagebinary", "rawimage", "rawdata", "datadump",
		"photoshopthumbnail", "thumbnaildata", "thumbnailimagebytes":
		return true
	}
	return strings.Contains(lower, "thumbnailimage") ||
		strings.Contains(lower, "previewimage") ||
		strings.Contains(lower, "jpgfromraw") ||
		strings.Contains(lower, "embeddedimage") ||
		strings.HasPrefix(lower, "mpimage") ||
		strings.HasSuffix(lower, "binary") ||
		(lower == "thumbnail") ||
		(lower == "coverart")
}

func sanitizeValue(value any, tag string, maxValueChars, depth int) (any, bool, bool) {
	if depth > 6 {
		return "[nested value omitted]", true, true
	}
	switch typed := value.(type) {
	case nil:
		return nil, true, false
	case json.Number:
		if i, err := typed.Int64(); err == nil {
			return i, true, false
		}
		if f, err := typed.Float64(); err == nil {
			return f, true, false
		}
		return typed.String(), true, false
	case float64:
		return typed, true, false
	case bool:
		return typed, true, false
	case string:
		return sanitizeString(typed, maxValueChars)
	case []any:
		limit := len(typed)
		cut := false
		if limit > 100 {
			limit = 100
			cut = true
		}
		out := make([]any, 0, limit)
		for i := 0; i < limit; i++ {
			item, keep, itemCut := sanitizeValue(typed[i], tag, maxValueChars, depth+1)
			if itemCut {
				cut = true
			}
			if keep {
				out = append(out, item)
			}
		}
		return out, true, cut
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make(map[string]any, len(keys))
		cut := false
		count := 0
		for _, key := range keys {
			if count >= 200 {
				cut = true
				break
			}
			if isBinaryTag(key) {
				continue
			}
			safeKey, _, keyCut := sanitizeString(key, 128)
			if keyCut {
				cut = true
			}
			if safeKey == "" {
				continue
			}
			item, keep, itemCut := sanitizeValue(typed[key], key, maxValueChars, depth+1)
			if itemCut {
				cut = true
			}
			if keep {
				out[safeKey] = item
				count++
			}
		}
		return out, true, cut
	default:
		return sanitizeString(valueString(typed), maxValueChars)
	}
}

func sanitizeString(value string, maxChars int) (string, bool, bool) {
	value = strings.ToValidUTF8(value, "\uFFFD")
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false, false
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "(binary data") || strings.HasPrefix(value, "base64:") {
		return "[binary data omitted]", true, false
	}
	if len(value) > 8192 && looksBase64(value) {
		return "[binary data omitted]", true, false
	}
	if maxChars <= 0 {
		maxChars = DefaultConfig().MaxTagValueChars
	}
	if utf8.RuneCountInString(value) <= maxChars {
		return value, true, false
	}
	runes := []rune(value)
	return string(runes[:maxChars]) + "... (truncated)", true, true
}

func looksBase64(value string) bool {
	clean := 0
	for _, r := range value {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '+' || r == '/' || r == '=' {
			clean++
			continue
		}
		return false
	}
	return clean > 4096 && clean*4 >= len(value)*3
}
