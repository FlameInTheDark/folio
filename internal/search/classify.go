package search

import "strings"

var extensionTypes = map[string]string{
	"jpg":     "image",
	"jpeg":    "image",
	"png":     "image",
	"gif":     "image",
	"svg":     "image",
	"webp":    "image",
	"avif":    "image",
	"heic":    "image",
	"mp4":     "video",
	"mov":     "video",
	"webm":    "video",
	"avi":     "video",
	"m4v":     "video",
	"wav":     "audio",
	"mp3":     "audio",
	"m4a":     "audio",
	"ogg":     "audio",
	"flac":    "audio",
	"docx":    "document",
	"doc":     "document",
	"odt":     "document",
	"txt":     "document",
	"md":      "document",
	"rtf":     "document",
	"xls":     "spreadsheet",
	"xlsx":    "spreadsheet",
	"ods":     "spreadsheet",
	"csv":     "spreadsheet",
	"numbers": "spreadsheet",
	"pdf":     "pdf",
	"ppt":     "presentation",
	"pptx":    "presentation",
	"odp":     "presentation",
	"key":     "presentation",
	"fig":     "design",
	"sketch":  "design",
	"psd":     "design",
	"ai":      "design",
	"xd":      "design",
	"zip":     "archive",
	"rar":     "archive",
	"7z":      "archive",
	"tar":     "archive",
	"gz":      "archive",
}

func Extension(name string) string {
	name = strings.TrimSpace(name)
	index := strings.LastIndex(name, ".")
	if index < 0 || index == len(name)-1 {
		return ""
	}
	return strings.ToLower(name[index+1:])
}

func FileType(mimeType, name string) string {
	if kind, ok := extensionTypes[Extension(name)]; ok {
		return kind
	}
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if index := strings.IndexByte(mimeType, ';'); index >= 0 {
		mimeType = strings.TrimSpace(mimeType[:index])
	}
	switch {
	case mimeType == "application/pdf":
		return "pdf"
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	case mimeType == "text/csv" || strings.Contains(mimeType, "spreadsheet"):
		return "spreadsheet"
	case strings.Contains(mimeType, "presentation"):
		return "presentation"
	case strings.HasPrefix(mimeType, "text/"):
		return "document"
	case strings.Contains(mimeType, "zip") || strings.Contains(mimeType, "compressed") || strings.Contains(mimeType, "tar"):
		return "archive"
	default:
		return "other"
	}
}
