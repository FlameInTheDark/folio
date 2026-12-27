package drive

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/jackc/pgx/v5"
)

func ingestDefaultConfig() []byte {
	return ingest.DefaultProfileConfigJSON()
}

// ValidateName enforces names that mount cleanly on Windows, macOS, and Linux.
func ValidateName(name string) error {
	if name == "" || len(name) > 255 || name == "." || name == ".." || !utf8.ValidString(name) {
		return httpError(http.StatusBadRequest, "invalid file or folder name")
	}
	if strings.ContainsAny(name, `/\<>:"|?*`) {
		return httpError(http.StatusBadRequest, "file or folder name contains unsupported characters")
	}
	if strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return httpError(http.StatusBadRequest, "file or folder name cannot end with a space or dot")
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == unicode.ReplacementChar {
			return httpError(http.StatusBadRequest, "file or folder name contains control characters")
		}
	}
	base := name
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	switch strings.ToUpper(base) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return httpError(http.StatusBadRequest, "file or folder name is reserved on Windows")
	}
	return nil
}

// CleanName trims a user-supplied file or folder name and validates it with the
// same rules used by the drive service.
func CleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if err := ValidateName(name); err != nil {
		return "", err
	}
	return name, nil
}

// SplitTreePath splits a relative tree path into validated segments.
func SplitTreePath(rel string) ([]string, error) {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return nil, nil
	}
	if strings.ContainsRune(rel, '\\') || strings.ContainsRune(rel, 0) {
		return nil, httpError(http.StatusBadRequest, "invalid path")
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsRune(part, '\\') || strings.ContainsRune(part, 0) {
			return nil, httpError(http.StatusBadRequest, "invalid path")
		}
	}
	return parts, nil
}

func (s *Service) Root(ctx context.Context, userID int64) (nodes.Node, error) {
	var root nodes.Node
	var err error
	if s.cache != nil {
		root, err = cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("drive:root:%d", userID), 10*time.Minute, func(ctx context.Context) (nodes.Node, error) {
			return s.nodes.GetRootNode(ctx, userID)
		})
	} else {
		root, err = s.nodes.GetRootNode(ctx, userID)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, httpError(http.StatusNotFound, "root not found")
		}
		return nodes.Node{}, unexpected(err, "load root")
	}
	return root, nil
}

// Resolve resolves a relative tree path ("", "a/b") to an owned node.
func (s *Service) Resolve(ctx context.Context, userID int64, rel string) (nodes.Node, error) {
	parts, err := SplitTreePath(rel)
	if err != nil {
		return nodes.Node{}, err
	}
	n, err := s.Root(ctx, userID)
	if err != nil {
		return nodes.Node{}, err
	}
	for _, part := range parts {
		if n.Kind == nodes.NodeKindFile {
			return nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		child, err := s.nodes.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: n.ID, Name: part})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nodes.Node{}, httpError(http.StatusNotFound, "not found")
			}
			return nodes.Node{}, unexpected(err, "resolve path")
		}
		if child.DeletedAt.Valid || child.OwnerID != userID {
			return nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		n = child
	}
	return n, nil
}

// ResolveCached resolves a relative tree path using short-lived positive
// path/node caches. It is intended for safe read paths such as WebDAV
// PROPFIND/GET, not for writes.
func (s *Service) ResolveCached(ctx context.Context, userID int64, rel string) (nodes.Node, error) {
	parts, err := SplitTreePath(rel)
	if err != nil {
		return nodes.Node{}, err
	}
	n, err := s.Root(ctx, userID)
	if err != nil {
		return nodes.Node{}, err
	}
	prefix := ""
	for _, part := range parts {
		if n.Kind == nodes.NodeKindFile {
			return nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		if prefix == "" {
			prefix = part
		} else {
			prefix = prefix + "/" + part
		}
		parentID := n.ID
		name := part
		load := func(ctx context.Context) (nodes.Node, error) {
			child, err := s.nodes.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: parentID, Name: name})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nodes.Node{}, httpError(http.StatusNotFound, "not found")
				}
				return nodes.Node{}, unexpected(err, "resolve path")
			}
			if child.DeletedAt.Valid || child.OwnerID != userID {
				return nodes.Node{}, httpError(http.StatusNotFound, "not found")
			}
			return child, nil
		}
		if s.cache != nil {
			n, err = cache.GetOrLoad(ctx, s.cache, fmt.Sprintf("drive:path:%d:%s", userID, prefix), 5*time.Second, load)
		} else {
			n, err = load(ctx)
		}
		if err != nil {
			return nodes.Node{}, err
		}
	}
	return n, nil
}

// ResolveParent resolves the parent folder and final name of a relative path.
func (s *Service) ResolveParent(ctx context.Context, userID int64, rel string) (nodes.Node, string, error) {
	parts, err := SplitTreePath(rel)
	if err != nil {
		return nodes.Node{}, "", err
	}
	if len(parts) == 0 {
		return nodes.Node{}, "", httpError(http.StatusForbidden, "the root cannot be modified")
	}
	parentRel := strings.Join(parts[:len(parts)-1], "/")
	parent, err := s.Resolve(ctx, userID, parentRel)
	if err != nil {
		return nodes.Node{}, "", err
	}
	if parent.Kind == nodes.NodeKindFile {
		return nodes.Node{}, "", httpError(http.StatusConflict, "parent is not a folder")
	}
	return parent, parts[len(parts)-1], nil
}

// NormalizeMime picks a useful MIME type for an uploaded file.
func NormalizeMime(provided, name string) string {
	provided = strings.ToLower(strings.TrimSpace(provided))
	if i := strings.IndexByte(provided, ';'); i >= 0 {
		provided = strings.TrimSpace(provided[:i])
	}
	if provided != "" && provided != "application/octet-stream" {
		return provided
	}
	if ext := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); ext != "" {
		if i := strings.IndexByte(ext, ';'); i >= 0 {
			ext = strings.TrimSpace(ext[:i])
		}
		return ext
	}
	if provided != "" {
		return provided
	}
	return "application/octet-stream"
}

func caseInsensitiveSiblingExists(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, parentID int64, name string, excludeID int64) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM nodes
		WHERE parent_id = $1::bigint
		  AND deleted_at IS NULL
		  AND lower(name) = lower($2::text)
		  AND id <> $3::bigint
	)`, parentID, name, excludeID).Scan(&exists)
	return exists, err
}
