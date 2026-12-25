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
	DefaultMaxEntries = 20000
	DefaultMaxNameLen = 1024

	maxCentralDirectoryBytes = 64 << 20
)

var (
	ErrUnsupported = errors.New("unsupported archive format")
	ErrEmpty       = errors.New("archive is empty")
	ErrInvalid     = errors.New("invalid archive")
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
	MaxEntries   int
	MaxNameBytes int
}

func DefaultLimits() Limits {
	return Limits{MaxEntries: DefaultMaxEntries, MaxNameBytes: DefaultMaxNameLen}
}

func (l Limits) normalized() Limits {
	if l.MaxEntries <= 0 {
		l.MaxEntries = DefaultMaxEntries
	}
	if l.MaxNameBytes <= 0 {
		l.MaxNameBytes = DefaultMaxNameLen
	}
	return l
}

func IsZipFile(name, mimeType string) bool {
	ext := ""
	if index := strings.LastIndex(name, "."); index >= 0 && index < len(name)-1 {
		ext = strings.ToLower(strings.TrimSpace(name[index+1:]))
	}
	if ext == "zip" {
		return true
	}
	mimeType = strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch mimeType {
	case "application/zip", "application/x-zip-compressed", "multipart/x-zip":
		return true
	default:
		return false
	}
}

type budgetReaderAt struct {
	reader io.ReaderAt
	used   int64
	limit  int64
}

func (b *budgetReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if b.used >= b.limit {
		return 0, errors.New("archive metadata limit exceeded")
	}
	n, err := b.reader.ReadAt(p, off)
	b.used += int64(n)
	if b.used > b.limit {
		return 0, errors.New("archive metadata limit exceeded")
	}
	return n, err
}

func ParseZip(ctx context.Context, reader io.ReaderAt, size int64, limits Limits) (*Structure, error) {
	if reader == nil || size <= 0 {
		return nil, ErrInvalid
	}
	limits = limits.normalized()
	budgeted := &budgetReaderAt{reader: reader, limit: maxCentralDirectoryBytes}
	zr, err := zip.NewReader(budgeted, size)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}

	folders := map[string]Entry{}
	files := map[string]Entry{}
	truncated := false

	addFolder := func(path string) bool {
		if path == "" {
			return false
		}
		if _, exists := folders[path]; exists {
			return false
		}
		if len(folders)+len(files) >= limits.MaxEntries {
			truncated = true
			return false
		}
		parts := strings.Split(path, "/")
		folders[path] = Entry{Path: path, Name: parts[len(parts)-1], Kind: "folder"}
		return true
	}
	addFolderChain := func(path string) bool {
		parts := strings.Split(path, "/")
		for index := 1; index <= len(parts); index++ {
			prefix := strings.Join(parts[:index], "/")
			addFolder(prefix)
			if truncated && len(folders)+len(files) >= limits.MaxEntries {
				return false
			}
		}
		return true
	}

	for _, file := range zr.File {
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if len(folders)+len(files) >= limits.MaxEntries {
			truncated = true
			break
		}
		rawName := file.Name
		isDir := strings.HasSuffix(rawName, "/") || strings.HasSuffix(rawName, "\\")
		if !isDir {
			isDir = file.FileInfo().IsDir()
		}
		path, ok := cleanArchivePath(rawName, limits.MaxNameBytes)
		if !ok {
			continue
		}
		parts := strings.Split(path, "/")
		if isDir {
			addFolderChain(path)
			continue
		}
		if _, exists := files[path]; exists {
			continue
		}
		if len(folders)+len(files)+1 > limits.MaxEntries {
			truncated = true
			break
		}
		for index := 1; index < len(parts); index++ {
			prefix := strings.Join(parts[:index], "/")
			if _, exists := folders[prefix]; exists {
				continue
			}
			if len(folders)+len(files)+1 > limits.MaxEntries {
				truncated = true
				break
			}
			folders[prefix] = Entry{Path: prefix, Name: parts[index-1], Kind: "folder"}
		}
		if truncated && len(folders)+len(files)+1 > limits.MaxEntries {
			break
		}
		sizeBytes := file.UncompressedSize64
		if sizeBytes > math.MaxInt64 {
			sizeBytes = math.MaxInt64
		}
		files[path] = Entry{
			Path:      path,
			Name:      parts[len(parts)-1],
			Kind:      "file",
			SizeBytes: int64(sizeBytes),
		}
	}

	entries := make([]Entry, 0, len(folders)+len(files))
	entries = append(entries, values(folders)...)
	entries = append(entries, values(files)...)
	if len(entries) == 0 {
		return nil, ErrEmpty
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return archivePathLess(entries[i], entries[j])
	})

	structure := &Structure{
		Format:    "zip",
		Entries:   entries,
		Truncated: truncated,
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
