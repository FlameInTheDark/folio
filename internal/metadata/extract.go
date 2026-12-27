package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"

	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
)

type ExtractInput struct {
	Path       string
	Name       string
	MimeType   string
	SizeBytes  int64
	StorageKey string
}

type Extractor struct {
	cfg      Config
	archives *archivepkg.Service
}

func NewExtractor(cfg Config, archives *archivepkg.Service) *Extractor {
	return &Extractor{cfg: cfg.Normalized(), archives: archives}
}

var (
	imageExtensions = map[string]struct{}{
		"jpg": {}, "jpeg": {}, "jpe": {}, "jif": {}, "jfif": {}, "png": {}, "apng": {}, "gif": {},
		"webp": {}, "bmp": {}, "dib": {}, "tif": {}, "tiff": {}, "heic": {}, "heif": {}, "hif": {},
		"avif": {}, "jxl": {}, "psd": {}, "psb": {}, "ico": {}, "cur": {}, "exr": {}, "hdr": {},
		"pcx": {}, "tga": {}, "dds": {}, "jp2": {}, "j2k": {}, "jpf": {}, "jpx": {},
		"cr2": {}, "cr3": {}, "crw": {}, "nef": {}, "nrw": {}, "arw": {}, "srf": {}, "sr2": {},
		"srw": {}, "raf": {}, "orf": {}, "rw2": {}, "rwl": {}, "dng": {}, "pef": {}, "x3f": {},
		"3fr": {}, "erf": {}, "kdc": {}, "dcr": {}, "iiq": {}, "mrw": {}, "mef": {}, "mos": {},
		"ndd": {}, "raw": {},
	}
	videoExtensions = map[string]struct{}{
		"mp4": {}, "m4v": {}, "mov": {}, "qt": {}, "mkv": {}, "webm": {}, "avi": {}, "wmv": {},
		"asf": {}, "flv": {}, "f4v": {}, "mpg": {}, "mpeg": {}, "mpe": {}, "m2v": {}, "ts": {},
		"mts": {}, "m2ts": {}, "3gp": {}, "3g2": {}, "ogv": {}, "vob": {}, "mxf": {}, "rm": {},
		"rmvb": {}, "divx": {},
	}
	audioExtensions = map[string]struct{}{
		"mp3": {}, "flac": {}, "wav": {}, "wave": {}, "aac": {}, "m4a": {}, "m4b": {}, "ogg": {},
		"oga": {}, "opus": {}, "wma": {}, "aiff": {}, "aif": {}, "aifc": {}, "alac": {}, "ape": {},
		"mid": {}, "midi": {}, "amr": {}, "mka": {}, "ac3": {}, "dts": {}, "spx": {}, "tta": {},
		"wv": {}, "mpc": {},
	}
	archiveExtensions = map[string]struct{}{
		"zip": {}, "tar": {}, "rar": {}, "7z": {},
	}
	textExtensions = map[string]struct{}{
		"txt": {}, "text": {}, "md": {}, "markdown": {}, "mdx": {}, "rst": {}, "adoc": {}, "log": {},
		"csv": {}, "tsv": {}, "json": {}, "jsonl": {}, "ndjson": {}, "geojson": {}, "xml": {},
		"xsl": {}, "xslt": {}, "html": {}, "htm": {}, "xhtml": {}, "css": {}, "scss": {}, "sass": {},
		"less": {}, "js": {}, "mjs": {}, "cjs": {}, "ts": {}, "tsx": {}, "jsx": {}, "go": {},
		"rs": {}, "py": {}, "rb": {}, "php": {}, "java": {}, "kt": {}, "kts": {}, "scala": {},
		"cs": {}, "c": {}, "cc": {}, "cpp": {}, "cxx": {}, "h": {}, "hpp": {}, "hh": {}, "swift": {},
		"m": {}, "mm": {}, "sh": {}, "bash": {}, "zsh": {}, "fish": {}, "ps1": {}, "bat": {},
		"cmd": {}, "sql": {}, "graphql": {}, "gql": {}, "toml": {}, "ini": {}, "cfg": {},
		"conf": {}, "yaml": {}, "yml": {}, "env": {}, "properties": {}, "gradle": {}, "tex": {},
		"latex": {}, "bib": {}, "org": {}, "proto": {}, "thrift": {}, "dart": {}, "lua": {},
		"pl": {}, "pm": {}, "r": {}, "rmd": {}, "vue": {}, "svelte": {}, "astro": {},
	}
)

func extensionOf(name string) string {
	index := strings.LastIndexByte(name, '.')
	if index < 0 || index == len(name)-1 {
		return ""
	}
	ext := strings.ToLower(strings.TrimSpace(name[index+1:]))
	if len(ext) > 16 {
		return ""
	}
	for _, r := range ext {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return ext
}

func kindFromMIME(mimeType string) string {
	mimeType = normalizeMIME(mimeType)
	switch mimeType {
	case "application/pdf":
		return KindPDF
	case "image/svg+xml":
		return KindSVG
	case "application/msword",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.template",
		"application/vnd.ms-word.document.macroenabled.12",
		"application/vnd.oasis.opendocument.text",
		"application/vnd.oasis.opendocument.text-template",
		"application/rtf", "text/rtf":
		return KindDocument
	case "application/vnd.ms-excel",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.template",
		"application/vnd.ms-excel.sheet.macroenabled.12",
		"application/vnd.oasis.opendocument.spreadsheet",
		"application/vnd.oasis.opendocument.spreadsheet-template":
		return KindSpreadsheet
	case "application/vnd.ms-powerpoint",
		"application/vnd.openxmlformats-officedocument.presentationml.presentation",
		"application/vnd.openxmlformats-officedocument.presentationml.template",
		"application/vnd.ms-powerpoint.presentation.macroenabled.12",
		"application/vnd.oasis.opendocument.presentation",
		"application/vnd.oasis.opendocument.presentation-template":
		return KindPresentation
	case "application/zip", "application/x-zip-compressed", "multipart/x-zip",
		"application/x-tar", "application/tar", "application/x-gtar", "application/x-ustar",
		"application/vnd.rar", "application/x-rar-compressed", "application/x-rar",
		"application/x-7z-compressed":
		return KindArchive
	}
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return KindImage
	case strings.HasPrefix(mimeType, "video/"):
		return KindVideo
	case strings.HasPrefix(mimeType, "audio/"):
		return KindAudio
	case strings.HasPrefix(mimeType, "text/"),
		mimeType == "application/json", strings.HasSuffix(mimeType, "+json"),
		mimeType == "application/xml", strings.HasSuffix(mimeType, "+xml"),
		mimeType == "application/javascript", mimeType == "application/x-javascript",
		mimeType == "application/yaml", mimeType == "application/x-yaml",
		mimeType == "application/toml", mimeType == "application/x-sh",
		mimeType == "application/x-httpd-php", mimeType == "application/sql":
		return KindText
	default:
		return ""
	}
}

// KindFor returns the broad file category used by the metadata API and UI.
func KindFor(name, mimeType string) string {
	ext := extensionOf(name)
	switch {
	case ext == "svg":
		return KindSVG
	case ext == "pdf":
		return KindPDF
	case isOfficeExtension(ext):
		return officeKindForExtension(ext)
	case hasExt(archiveExtensions, ext):
		return KindArchive
	case hasExt(imageExtensions, ext):
		return KindImage
	case hasExt(videoExtensions, ext):
		return KindVideo
	case hasExt(audioExtensions, ext):
		return KindAudio
	case hasExt(textExtensions, ext):
		return KindText
	}
	if kind := kindFromMIME(mimeType); kind != "" {
		return kind
	}
	return KindOther
}

func hasExt(set map[string]struct{}, ext string) bool {
	_, ok := set[ext]
	return ok
}

func refineKindFromDetected(kind, detected string) string {
	if kind != KindOther {
		return kind
	}
	detected = normalizeMIME(detected)
	switch {
	case detected == "application/pdf":
		return KindPDF
	case detected == "image/svg+xml":
		return KindSVG
	case strings.HasPrefix(detected, "image/"):
		return KindImage
	case strings.HasPrefix(detected, "video/"):
		return KindVideo
	case strings.HasPrefix(detected, "audio/"):
		return KindAudio
	case detected == "application/zip" || detected == "application/x-rar" || detected == "application/x-7z-compressed":
		return KindArchive
	default:
		return kind
	}
}

func formatFallback(name, kind string) string {
	ext := extensionOf(name)
	switch kind {
	case KindPDF:
		return "PDF"
	case KindSVG:
		return "SVG"
	case KindImage, KindVideo, KindAudio, KindDocument, KindSpreadsheet, KindPresentation:
		switch ext {
		case "jpg", "jpeg", "jpe":
			return "JPEG"
		case "tif", "tiff":
			return "TIFF"
		default:
			if ext != "" {
				return strings.ToUpper(ext)
			}
		}
	case KindText:
		switch ext {
		case "json", "jsonl", "ndjson", "geojson":
			return "JSON"
		case "csv":
			return "CSV"
		case "tsv":
			return "TSV"
		case "md", "markdown", "mdx":
			return "Markdown"
		case "xml", "xsl", "xslt":
			return "XML"
		case "html", "htm", "xhtml":
			return "HTML"
		}
		if ext != "" {
			return strings.ToUpper(ext)
		}
		return "Text"
	}
	return ""
}

// Extract runs the bounded extractor pipeline for a downloaded file.
func (e *Extractor) Extract(ctx context.Context, in ExtractInput) (*Document, string, string, error) {
	if ctx.Err() != nil {
		return nil, "", "", ctx.Err()
	}
	kind := KindFor(in.Name, in.MimeType)
	detectedMIME := ""
	if file, err := os.Open(in.Path); err == nil {
		sample := make([]byte, 512)
		n, readErr := file.Read(sample)
		_ = file.Close()
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return nil, "", "", readErr
		}
		detectedMIME = normalizeMIME(http.DetectContentType(sample[:n]))
	} else {
		return nil, "", "", err
	}
	kind = refineKindFromDetected(kind, detectedMIME)
	doc := &Document{
		SchemaVersion: SchemaVersion,
		Kind:          kind,
		Common:        CommonInfo{DetectedMIME: detectedMIME},
	}

	var tags map[string]map[string]any
	var exifMIME string
	if kind != KindText {
		fast := kind == KindVideo || kind == KindAudio
		summary, err := e.runExifTool(ctx, in.Path, fast)
		if err != nil {
			if ctx.Err() != nil {
				return nil, "", "", ctx.Err()
			}
			doc.Notes = appendUnique(doc.Notes, toolNote("ExifTool", err))
		} else if summary != nil {
			tags = summary.Tags
			if len(tags) > 0 {
				doc.Tags = tags
			}
			doc.Common.Format = summary.Format
			exifMIME = summary.MIME
			if summary.Truncated {
				doc.Notes = appendUnique(doc.Notes, "raw tags were truncated to the configured limit")
			}
			if summary.ValueCut {
				doc.Notes = appendUnique(doc.Notes, "some metadata values were truncated")
			}
		}
	}

	switch kind {
	case KindImage:
		header := inspectImageHeader(in.Path)
		info := buildImageInfo(doc, tags, header)
		doc.Image = info
	case KindVideo:
		out, err := e.runFFprobe(ctx, in.Path)
		if err != nil {
			if ctx.Err() != nil {
				return nil, "", "", ctx.Err()
			}
			doc.Notes = appendUnique(doc.Notes, toolNote("ffprobe", err))
		} else {
			doc.Video = buildVideoInfo(out, in.SizeBytes)
			if doc.Video == nil {
				doc.Notes = appendUnique(doc.Notes, "ffprobe did not find media stream details")
			}
		}
	case KindAudio:
		out, err := e.runFFprobe(ctx, in.Path)
		if err != nil {
			if ctx.Err() != nil {
				return nil, "", "", ctx.Err()
			}
			doc.Notes = appendUnique(doc.Notes, toolNote("ffprobe", err))
		} else {
			doc.Audio = buildAudioInfo(out, in.SizeBytes)
			if doc.Audio == nil {
				doc.Notes = appendUnique(doc.Notes, "ffprobe did not find media stream details")
			}
		}
	case KindPDF:
		info, notes := e.buildPDFInfo(ctx, tags, in.Path, in.SizeBytes)
		if ctx.Err() != nil {
			return nil, "", "", ctx.Err()
		}
		doc.PDF = info
		for _, note := range notes {
			doc.Notes = appendUnique(doc.Notes, note)
		}
	case KindDocument, KindSpreadsheet, KindPresentation:
		info, notes := e.extractOffice(in.Path, in.Name, tags)
		if info != nil {
			fillOfficeFromTags(info, tags)
			doc.Office = info
		} else if isOfficeExtension(extensionOf(in.Name)) {
			// Legacy binary Office formats rely on ExifTool tags.
			doc.Office = nil
		}
		for _, note := range notes {
			doc.Notes = appendUnique(doc.Notes, note)
		}
	case KindArchive:
		info, err := e.buildArchiveInfo(ctx, in.Name, in.MimeType, in.StorageKey, in.SizeBytes)
		if err != nil {
			return nil, "", "", err
		}
		doc.Archive = info
	case KindSVG:
		info, err := e.extractText(in.Path, in.Name, in.MimeType)
		if err != nil {
			return nil, "", "", err
		}
		doc.Text = info
	case KindText:
		info, err := e.extractText(in.Path, in.Name, in.MimeType)
		if err != nil {
			return nil, "", "", err
		}
		doc.Text = info
	case KindOther:
		// ExifTool tags are the only source for unknown types.
	}

	if doc.Common.Format == "" {
		if doc.Archive != nil && doc.Archive.Format != "" {
			doc.Common.Format = strings.ToUpper(doc.Archive.Format)
		} else {
			doc.Common.Format = formatFallback(in.Name, kind)
		}
	}
	switch kind {
	case KindDocument, KindSpreadsheet, KindPresentation:
		if ext := extensionOf(in.Name); ext != "" {
			doc.Common.Format = strings.ToUpper(ext)
		}
	}
	if doc.Image != nil && doc.Image.Format == "" {
		doc.Image.Format = doc.Common.Format
	}
	doc.Common.MIMETypeMatch = mimeTypeMatchPointer(in.MimeType, exifMIME, detectedMIME, kind)

	status := StatusReady
	errMsg := ""
	switch kind {
	case KindOther:
		if doc.Common.Format == "" && len(tags) == 0 {
			status = StatusUnsupported
			errMsg = "no detailed metadata is available for this file type"
		}
	case KindDocument, KindSpreadsheet, KindPresentation:
		if doc.Office == nil && len(tags) == 0 {
			status = StatusUnsupported
			errMsg = "no detailed metadata is available for this file type"
		}
	}
	return doc, status, errMsg, nil
}

func mimeTypeMatchPointer(declared, exifMIME, detected, kind string) *bool {
	declared = normalizeMIME(declared)
	if declared == "" || declared == "application/octet-stream" {
		return nil
	}
	match := true
	if exifMIME = normalizeMIME(exifMIME); exifMIME != "" && exifMIME != declared {
		if !compatibleMIME(declared, exifMIME, kind) {
			match = false
		}
	}
	if detected = normalizeMIME(detected); detected != "" && detected != "application/octet-stream" && !compatibleMIME(declared, detected, kind) {
		match = false
	}
	return &match
}

func compatibleMIME(left, right, kind string) bool {
	left = normalizeMIME(left)
	right = normalizeMIME(right)
	if left == right {
		return true
	}
	if left == "application/octet-stream" || right == "application/octet-stream" {
		return true
	}
	family := func(mimeType string) string {
		switch {
		case strings.HasPrefix(mimeType, "image/"):
			return "image"
		case strings.HasPrefix(mimeType, "video/"):
			return "video"
		case strings.HasPrefix(mimeType, "audio/"):
			return "audio"
		case strings.HasPrefix(mimeType, "text/"):
			return "text"
		case mimeType == "application/pdf":
			return "pdf"
		case mimeType == "application/json" || strings.HasSuffix(mimeType, "+json"):
			return "json"
		case mimeType == "application/xml" || strings.HasSuffix(mimeType, "+xml"):
			return "xml"
		case mimeType == "application/zip" || mimeType == "application/x-zip-compressed":
			return "zip"
		}
		return mimeType
	}
	leftFamily, rightFamily := family(left), family(right)
	if leftFamily == rightFamily {
		return true
	}
	if kind == KindSVG && (left == "image/svg+xml" || right == "image/svg+xml") {
		return true
	}
	if kind == KindText {
		isTextual := func(value string) bool {
			return value == "text" || value == "json" || value == "xml"
		}
		if isTextual(leftFamily) && isTextual(rightFamily) {
			return true
		}
	}
	if kind == KindDocument || kind == KindSpreadsheet || kind == KindPresentation {
		if rightFamily == "zip" {
			return true
		}
	}
	if left == "application/gzip" || right == "application/gzip" {
		return kind == KindArchive
	}
	return false
}

// encodeDocument serializes a document while enforcing the configured JSON
// budget, progressively shedding raw tags if necessary.
func encodeDocument(doc *Document, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultConfig().MaxJSONBytes
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	for len(data) > maxBytes && len(doc.Tags) > 0 {
		doc.Tags = halveTags(doc.Tags)
		doc.Notes = appendUnique(doc.Notes, "raw tags were trimmed to fit the storage limit")
		if len(doc.Tags) == 0 {
			doc.Tags = nil
		}
		data, err = json.Marshal(doc)
		if err != nil {
			return nil, err
		}
	}
	if len(data) > maxBytes {
		doc.Tags = nil
		data, err = json.Marshal(doc)
		if err != nil {
			return nil, err
		}
	}
	if len(data) > maxBytes {
		return nil, errors.New("metadata document exceeds storage limit")
	}
	return data, nil
}

func halveTags(tags map[string]map[string]any) map[string]map[string]any {
	groups := make([]string, 0, len(tags))
	for group := range tags {
		groups = append(groups, group)
	}
	sort.Strings(groups)
	out := make(map[string]map[string]any, len(tags))
	for _, group := range groups {
		values := tags[group]
		if len(values) <= 1 {
			continue
		}
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		keep := (len(keys) + 1) / 2
		if keep >= len(keys) {
			keep = len(keys) - 1
		}
		if keep <= 0 {
			continue
		}
		trimmed := make(map[string]any, keep)
		for _, key := range keys[:keep] {
			trimmed[key] = values[key]
		}
		out[group] = trimmed
	}
	if len(out) == 0 && len(tags) > 1 {
		// All groups had a single tag; drop the last group to make progress.
		delete(tags, groups[len(groups)-1])
		return tags
	}
	return out
}
