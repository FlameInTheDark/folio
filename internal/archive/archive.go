package archive

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	DefaultMaxEntries  = 20000
	DefaultMaxNameLen  = 1024
	defaultMaxMetadata = 128 << 20
	defaultMaxHeader   = 16 << 20
	maxZipMetadata     = 64 << 20
)

type Format string

const (
	FormatZip Format = "zip"
	FormatTar Format = "tar"
	FormatRAR Format = "rar"
	Format7z  Format = "7z"
)

var (
	ErrUnsupported   = errors.New("unsupported archive format")
	ErrEmpty         = errors.New("archive is empty")
	ErrInvalid       = errors.New("invalid archive")
	ErrEncrypted     = errors.New("archive headers are encrypted")
	ErrMultiVolume   = errors.New("multi-volume archives are not supported")
	ErrLimitExceeded = errors.New("archive structure limit exceeded")
)

type Entry struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Kind      string `json:"kind" enums:"file,folder"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

type Structure struct {
	Format      string  `json:"format"`
	Entries     []Entry `json:"entries"`
	FileCount   int     `json:"file_count"`
	FolderCount int     `json:"folder_count"`
	TotalBytes  int64   `json:"total_bytes"`
	Truncated   bool    `json:"truncated"`
}

type Limits struct {
	MaxEntries       int
	MaxNameBytes     int
	MaxMetadataBytes int64
	MaxHeaderBytes   int64
}

func DefaultLimits() Limits {
	return Limits{
		MaxEntries:       DefaultMaxEntries,
		MaxNameBytes:     DefaultMaxNameLen,
		MaxMetadataBytes: defaultMaxMetadata,
		MaxHeaderBytes:   defaultMaxHeader,
	}
}

func (l Limits) normalized() Limits {
	if l.MaxEntries <= 0 {
		l.MaxEntries = DefaultMaxEntries
	}
	if l.MaxNameBytes <= 0 {
		l.MaxNameBytes = DefaultMaxNameLen
	}
	if l.MaxMetadataBytes <= 0 {
		l.MaxMetadataBytes = defaultMaxMetadata
	}
	if l.MaxHeaderBytes <= 0 {
		l.MaxHeaderBytes = defaultMaxHeader
	}
	return l
}

// DetectFormat identifies supported archive formats by extension first and
// MIME type second. Compressed tarballs and other formats are intentionally not
// supported because listing them would require downloading the whole object.
func DetectFormat(name, mimeType string) string {
	ext := ""
	if index := strings.LastIndex(name, "."); index >= 0 && index < len(name)-1 {
		ext = strings.ToLower(strings.TrimSpace(name[index+1:]))
	}
	switch ext {
	case "zip":
		return string(FormatZip)
	case "tar":
		return string(FormatTar)
	case "rar":
		return string(FormatRAR)
	case "7z":
		return string(Format7z)
	}
	mimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch mimeType {
	case "application/zip", "application/x-zip-compressed", "multipart/x-zip":
		return string(FormatZip)
	case "application/x-tar", "application/tar", "application/x-gtar", "application/x-ustar":
		return string(FormatTar)
	case "application/vnd.rar", "application/x-rar-compressed", "application/x-rar":
		return string(FormatRAR)
	case "application/x-7z-compressed":
		return string(Format7z)
	default:
		return ""
	}
}

func IsZipFile(name, mimeType string) bool {
	return DetectFormat(name, mimeType) == string(FormatZip)
}

func IsSupportedArchive(name, mimeType string) bool {
	return DetectFormat(name, mimeType) != ""
}

type treeBuilder struct {
	limits    Limits
	folders   map[string]Entry
	files     map[string]Entry
	truncated bool
	stopped   bool
}

func newTreeBuilder(limits Limits) *treeBuilder {
	return &treeBuilder{
		limits:  limits.normalized(),
		folders: make(map[string]Entry),
		files:   make(map[string]Entry),
	}
}

func (b *treeBuilder) full() bool {
	return len(b.folders)+len(b.files) >= b.limits.MaxEntries
}

func (b *treeBuilder) addFolderChain(path string) {
	parts := strings.Split(path, "/")
	for index := 1; index <= len(parts); index++ {
		prefix := strings.Join(parts[:index], "/")
		if _, exists := b.folders[prefix]; exists {
			continue
		}
		if b.full() {
			b.truncated = true
			b.stopped = true
			return
		}
		b.folders[prefix] = Entry{Path: prefix, Name: parts[index-1], Kind: "folder"}
	}
}

func (b *treeBuilder) add(rawPath, kind string, sizeBytes int64) {
	path, ok := cleanArchivePath(rawPath, b.limits.MaxNameBytes)
	if !ok {
		return
	}
	if kind == "folder" {
		b.addFolderChain(path)
		return
	}
	if _, exists := b.files[path]; exists {
		return
	}
	parts := strings.Split(path, "/")
	for index := 1; index < len(parts); index++ {
		prefix := strings.Join(parts[:index], "/")
		if _, exists := b.folders[prefix]; exists {
			continue
		}
		if b.full() {
			b.truncated = true
			b.stopped = true
			return
		}
		b.folders[prefix] = Entry{Path: prefix, Name: parts[index-1], Kind: "folder"}
	}
	if b.full() {
		b.truncated = true
		b.stopped = true
		return
	}
	if sizeBytes < 0 {
		sizeBytes = 0
	}
	b.files[path] = Entry{
		Path:      path,
		Name:      parts[len(parts)-1],
		Kind:      "file",
		SizeBytes: sizeBytes,
	}
}

func (b *treeBuilder) build(format string) (*Structure, error) {
	entries := make([]Entry, 0, len(b.folders)+len(b.files))
	entries = append(entries, values(b.folders)...)
	entries = append(entries, values(b.files)...)
	if len(entries) == 0 {
		return nil, ErrEmpty
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return archivePathLess(entries[i], entries[j])
	})

	structure := &Structure{
		Format:    format,
		Entries:   entries,
		Truncated: b.truncated,
	}
	for _, entry := range entries {
		if entry.Kind == "folder" {
			structure.FolderCount++
			continue
		}
		structure.FileCount++
		if entry.SizeBytes > 0 && structure.TotalBytes <= math.MaxInt64-entry.SizeBytes {
			structure.TotalBytes += entry.SizeBytes
		} else if entry.SizeBytes > 0 {
			structure.TotalBytes = math.MaxInt64
		}
	}
	return structure, nil
}

type budgetReaderAt struct {
	reader   io.ReaderAt
	used     int64
	limit    int64
	exceeded bool
}

func (b *budgetReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if b.limit > 0 && b.used >= b.limit {
		b.exceeded = true
		return 0, ErrLimitExceeded
	}
	n, err := b.reader.ReadAt(p, off)
	b.used += int64(n)
	if b.limit > 0 && b.used > b.limit {
		b.exceeded = true
		return 0, ErrLimitExceeded
	}
	return n, err
}

func ParseZip(ctx context.Context, reader io.ReaderAt, size int64, limits Limits) (*Structure, error) {
	if reader == nil || size <= 0 {
		return nil, ErrInvalid
	}
	limits = limits.normalized()
	limit := limits.MaxMetadataBytes
	if limit > maxZipMetadata {
		limit = maxZipMetadata
	}
	budgeted := &budgetReaderAt{reader: reader, limit: limit}
	zr, err := zip.NewReader(budgeted, size)
	if err != nil {
		if budgeted.exceeded {
			return nil, ErrLimitExceeded
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}

	builder := newTreeBuilder(limits)
	for _, file := range zr.File {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if builder.full() {
			builder.truncated = true
			break
		}
		rawName := file.Name
		isDir := strings.HasSuffix(rawName, "/") || strings.HasSuffix(rawName, "\\")
		if !isDir {
			isDir = file.FileInfo().IsDir()
		}
		sizeBytes := file.UncompressedSize64
		if sizeBytes > math.MaxInt64 {
			sizeBytes = math.MaxInt64
		}
		kind := "file"
		if isDir {
			kind = "folder"
		}
		builder.add(rawName, kind, int64(sizeBytes))
		if builder.stopped {
			break
		}
	}
	return builder.build(string(FormatZip))
}

func values(items map[string]Entry) []Entry {
	out := make([]Entry, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

func cleanArchivePath(raw string, maxBytes int) (string, bool) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxNameLen
	}
	raw = strings.ReplaceAll(raw, "\\", "/")
	for strings.HasPrefix(raw, "./") {
		raw = raw[2:]
	}
	raw = strings.TrimSuffix(raw, "/")
	if raw == "" || strings.HasPrefix(raw, "/") || len(raw) > maxBytes || !utf8.ValidString(raw) {
		return "", false
	}
	if strings.ContainsRune(raw, 0) {
		return "", false
	}
	parts := strings.Split(raw, "/")
	out := make([]string, 0, len(parts))
	for index, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
		if index == 0 && len(part) >= 2 && part[1] == ':' {
			return "", false
		}
		if strings.IndexFunc(part, func(r rune) bool { return unicode.IsControl(r) }) >= 0 {
			return "", false
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, "/"), true
}

func archivePathLess(a, b Entry) bool {
	as := strings.Split(strings.ToLower(a.Path), "/")
	bs := strings.Split(strings.ToLower(b.Path), "/")
	for index := 0; index < len(as) && index < len(bs); index++ {
		if as[index] == bs[index] {
			continue
		}
		return as[index] < bs[index]
	}
	if len(as) != len(bs) {
		return len(as) < len(bs)
	}
	if a.Kind != b.Kind {
		return a.Kind == "folder"
	}
	return a.Path < b.Path
}

func TreeText(archiveName string, structure *Structure, maxChars int) string {
	if structure == nil {
		return ""
	}
	if maxChars <= 0 {
		maxChars = 2 << 20
	}
	var b strings.Builder
	header := fmt.Sprintf(
		"Archive: %s\nSummary: %d folders, %d files, %s uncompressed\nStructure:\n",
		archiveName, structure.FolderCount, structure.FileCount, formatBytes(structure.TotalBytes),
	)
	b.WriteString(header)
	used := utf8.RuneCountInString(header)
	if structure.Truncated {
		note := "Note: archive contains too many entries; the listing below is truncated.\n"
		b.WriteString(note)
		used += utf8.RuneCountInString(note)
	}
	written := 0
	for _, entry := range structure.Entries {
		depth := strings.Count(entry.Path, "/")
		indent := strings.Repeat("  ", depth)
		name := entry.Name
		if entry.Kind == "folder" {
			name += "/"
		}
		line := indent + name
		if entry.Kind == "file" {
			line += " — " + formatBytes(entry.SizeBytes)
		}
		line += "\n"
		lineLen := utf8.RuneCountInString(line)
		if used+lineLen > maxChars {
			break
		}
		b.WriteString(line)
		used += lineLen
		written++
	}
	if written < len(structure.Entries) {
		remaining := len(structure.Entries) - written
		note := fmt.Sprintf("… %d more entries omitted\n", remaining)
		if used+utf8.RuneCountInString(note) <= maxChars+128 {
			b.WriteString(note)
		}
	}
	return b.String()
}

func formatBytes(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	value := float64(bytes)
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}
