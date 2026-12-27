package metadata

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var preferredGroups = []string{
	"EXIF", "XMP", "IPTC", "File", "Composite", "QuickTime", "Matroska", "PDF",
	"ICC_Profile", "MakerNotes", "PNG", "GIF", "RIFF", "JFIF", "Photoshop",
}

func valueString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case json.Number:
		return typed.String()
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case bool:
		return strconv.FormatBool(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if s := valueString(item); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case []string:
		return strings.Join(typed, ", ")
	default:
		return fmt.Sprint(typed)
	}
}

func valueFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		if f, err := typed.Float64(); err == nil {
			return f, true
		}
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(typed), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func valueInt(value any) (int, bool) {
	switch typed := value.(type) {
	case json.Number:
		if i, err := typed.Int64(); err == nil {
			return int(i), true
		}
		if f, err := typed.Float64(); err == nil {
			return int(f), true
		}
	case float64:
		return int(typed), true
	case float32:
		return int(typed), true
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case int32:
		return int(typed), true
	case string:
		raw := strings.TrimSpace(typed)
		if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return int(i), true
		}
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			return int(f), true
		}
	}
	return 0, false
}

func valueInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		if i, err := typed.Int64(); err == nil {
			return i, true
		}
		if f, err := typed.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case int32:
		return int64(typed), true
	case string:
		raw := strings.TrimSpace(typed)
		if i, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			return int64(f), true
		}
	}
	return 0, false
}

func valueBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "yes", "on", "1":
			return true, true
		case "false", "no", "off", "0":
			return false, true
		}
	}
	return false, false
}

func valueStrings(value any) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s := strings.TrimSpace(valueString(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return append([]string(nil), typed...)
	case string:
		raw := strings.TrimSpace(typed)
		if raw == "" {
			return nil
		}
		parts := strings.Split(raw, ",")
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			if s := strings.TrimSpace(part); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		if s := strings.TrimSpace(valueString(typed)); s != "" {
			return []string{s}
		}
	}
	return nil
}

func lookupTag(tags map[string]map[string]any, group string, names ...string) (any, bool) {
	if len(tags) == 0 {
		return nil, false
	}
	var groups []string
	if group != "" {
		groups = []string{group}
	} else {
		known := make(map[string]struct{}, len(preferredGroups))
		for _, name := range preferredGroups {
			known[name] = struct{}{}
		}
		extra := make([]string, 0)
		for name := range tags {
			if _, ok := known[name]; !ok {
				extra = append(extra, name)
			}
		}
		sort.Strings(extra)
		groups = append(append([]string{}, preferredGroups...), extra...)
	}
	for _, target := range names {
		for _, groupName := range groups {
			values, ok := tags[groupName]
			if !ok {
				continue
			}
			if value, ok := values[target]; ok {
				return value, true
			}
			keys := make([]string, 0, len(values))
			for key := range values {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if tagSuffix(key) == target || strings.EqualFold(tagSuffix(key), target) {
					return values[key], true
				}
			}
		}
	}
	return nil, false
}

func tagSuffix(key string) string {
	if index := strings.LastIndexByte(key, ':'); index >= 0 {
		return key[index+1:]
	}
	return key
}

func lookupString(tags map[string]map[string]any, group string, names ...string) string {
	if value, ok := lookupTag(tags, group, names...); ok {
		return strings.TrimSpace(valueString(value))
	}
	return ""
}

func lookupFloat(tags map[string]map[string]any, group string, names ...string) (float64, bool) {
	if value, ok := lookupTag(tags, group, names...); ok {
		return valueFloat(value)
	}
	return 0, false
}

func lookupInt(tags map[string]map[string]any, group string, names ...string) (int, bool) {
	if value, ok := lookupTag(tags, group, names...); ok {
		return valueInt(value)
	}
	return 0, false
}

func lookupBool(tags map[string]map[string]any, group string, names ...string) (bool, bool) {
	if value, ok := lookupTag(tags, group, names...); ok {
		return valueBool(value)
	}
	return false, false
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

func aspectRatio(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	a, b := width, height
	for b != 0 {
		a, b = b, a%b
	}
	if a <= 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d", width/a, height/a)
}

func normalizeExifDate(raw, offset string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "T") {
		return raw
	}
	for _, layout := range []string{"2006:01:02 15:04:05", "2006:01:02 15:04:05.999999999", "2006:01:02"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			base := parsed.Format("2006-01-02T15:04:05")
			if len(layout) == len("2006:01:02") {
				base = parsed.Format("2006-01-02")
			}
			if offset = strings.TrimSpace(offset); offset != "" {
				return base + offset
			}
			return base
		}
	}
	return raw
}

func formatExposureTime(seconds float64) string {
	if seconds <= 0 {
		return ""
	}
	if seconds < 1 {
		denom := math.Round(1 / seconds)
		if denom >= 2 && denom <= 1_000_000 {
			return fmt.Sprintf("1/%d", int(denom))
		}
	}
	return strconv.FormatFloat(round4(seconds), 'f', -1, 64)
}

func formatOrientation(value int) string {
	switch value {
	case 1:
		return "Horizontal (normal)"
	case 2:
		return "Mirror horizontal"
	case 3:
		return "Rotate 180"
	case 4:
		return "Mirror vertical"
	case 5:
		return "Mirror horizontal and rotate 270 CW"
	case 6:
		return "Rotate 90 CW"
	case 7:
		return "Mirror horizontal and rotate 90 CW"
	case 8:
		return "Rotate 270 CW"
	default:
		return ""
	}
}

func formatColorSpace(tags map[string]map[string]any, rawValue any) string {
	if rawValue != nil {
		if i, ok := valueInt(rawValue); ok {
			switch i {
			case 1:
				return "sRGB"
			case 2:
				return "Adobe RGB"
			case 65535:
				return "Uncalibrated"
			}
		}
		if s := strings.TrimSpace(valueString(rawValue)); s != "" {
			return s
		}
	}
	return lookupString(tags, "ICC_Profile", "ColorSpaceData", "ColorSpace")
}

func formatExposureProgram(value int) string {
	switch value {
	case 0:
		return "Not defined"
	case 1:
		return "Manual"
	case 2:
		return "Program AE"
	case 3:
		return "Aperture-priority AE"
	case 4:
		return "Shutter speed priority AE"
	case 5:
		return "Creative"
	case 6:
		return "Action"
	case 7:
		return "Portrait"
	case 8:
		return "Landscape"
	case 9:
		return "Bulb"
	default:
		return ""
	}
}

func formatExposureMode(value int) string {
	switch value {
	case 0:
		return "Auto"
	case 1:
		return "Manual"
	case 2:
		return "Auto bracket"
	default:
		return ""
	}
}

func formatMeteringMode(value int) string {
	switch value {
	case 0:
		return "Unknown"
	case 1:
		return "Average"
	case 2:
		return "Center-weighted average"
	case 3:
		return "Spot"
	case 4:
		return "Multi-spot"
	case 5:
		return "Multi-segment"
	case 6:
		return "Partial"
	case 255:
		return "Other"
	default:
		return ""
	}
}

func formatFlash(value int) string {
	switch value {
	case 0:
		return "No flash"
	case 1:
		return "Fired"
	case 5:
		return "Fired, return light not detected"
	case 7:
		return "Fired, return light detected"
	case 8:
		return "On, did not fire"
	case 9:
		return "Fired, compulsory flash mode"
	case 16:
		return "Off, did not fire"
	case 24:
		return "Auto, did not fire"
	case 25:
		return "Auto, fired"
	case 29:
		return "Auto, fired, return light not detected"
	case 31:
		return "Auto, fired, return light detected"
	case 32:
		return "No flash function"
	case 65:
		return "Fired, red-eye reduction"
	case 69:
		return "Fired, red-eye reduction, return light not detected"
	case 71:
		return "Fired, red-eye reduction, return light detected"
	case 73:
		return "Fired, compulsory flash mode, red-eye reduction"
	case 77:
		return "Fired, compulsory flash mode, red-eye reduction, return light not detected"
	case 79:
		return "Fired, compulsory flash mode, red-eye reduction, return light detected"
	case 89:
		return "Fired, auto mode, red-eye reduction"
	case 93:
		return "Fired, auto mode, red-eye reduction, return light not detected"
	case 95:
		return "Fired, auto mode, red-eye reduction, return light detected"
	default:
		if value&0x40 != 0 {
			return "Fired"
		}
		return fmt.Sprintf("Mode %d", value)
	}
}

func formatWhiteBalance(value int) string {
	switch value {
	case 0:
		return "Auto"
	case 1:
		return "Manual"
	default:
		return ""
	}
}

func formatLightSource(value int) string {
	switch value {
	case 0:
		return "Unknown"
	case 1:
		return "Daylight"
	case 2:
		return "Fluorescent"
	case 3:
		return "Tungsten (incandescent)"
	case 4:
		return "Flash"
	case 9:
		return "Fine weather"
	case 10:
		return "Cloudy"
	case 11:
		return "Shade"
	case 12:
		return "Daylight fluorescent (D 5700-7100K)"
	case 13:
		return "Day white fluorescent (N 4600-5500K)"
	case 14:
		return "Cool white fluorescent (W 3800-4500K)"
	case 15:
		return "White fluorescent (WW 3250-3800K)"
	case 16:
		return "Warm white fluorescent (L 2600-3250K)"
	case 17:
		return "Standard light A"
	case 18:
		return "Standard light B"
	case 19:
		return "Standard light C"
	case 20:
		return "D55"
	case 21:
		return "D65"
	case 22:
		return "D75"
	case 23:
		return "D50"
	case 24:
		return "ISO studio tungsten"
	case 255:
		return "Other"
	default:
		return ""
	}
}

func formatCompression(value any) string {
	if i, ok := valueInt(value); ok {
		switch i {
		case 1:
			return "Uncompressed"
		case 2:
			return "CCITT 1D"
		case 3:
			return "T4/Group 3 Fax"
		case 4:
			return "T6/Group 4 Fax"
		case 5:
			return "LZW"
		case 6:
			return "JPEG (old-style)"
		case 7:
			return "JPEG"
		case 8:
			return "Adobe Deflate"
		case 32773:
			return "PackBits"
		case 34712:
			return "JPEG 2000"
		case 34892:
			return "Lossy JPEG"
		case 34925:
			return "LZMA2"
		case 50000:
			return "Zstandard"
		case 50001:
			return "WebP"
		default:
			return strconv.Itoa(i)
		}
	}
	return strings.TrimSpace(valueString(value))
}

func cleanText(value string, maxRunes int) string {
	value = strings.ToValidUTF8(value, "\uFFFD")
	value = strings.TrimSpace(value)
	if maxRunes <= 0 || utf8.RuneCountInString(value) <= maxRunes {
		return value
	}
	runes := []rune(value)
	return string(runes[:maxRunes]) + "..."
}
