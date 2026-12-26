package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// SearchFiles searches indexed files
// @ID searchFiles
// @Summary      Search files
// @Description  Searches the current user's indexed files by name and, when enabled, text content. Supports filters by file type, extension, MIME type, size and upload date, plus sorting and pagination.
// @Tags         search
// @Produce      json
// @Param        q               query     string  false  "Search query"
// @Param        folder_id       query     string  false  "Folder id to search inside, including all subfolders"
// @Param        file_type       query     string  false  "File type filter (image, pdf, document, ...)"
// @Param        extension       query     string  false  "File extension filter"
// @Param        mime_type       query     string  false  "MIME type filter"
// @Param        min_size        query     int     false  "Minimum size in bytes"
// @Param        max_size        query     int     false  "Maximum size in bytes"
// @Param        uploaded_after  query     string  false  "Uploaded after date/time (RFC3339 or YYYY-MM-DD)"
// @Param        uploaded_before query     string  false  "Uploaded before date/time (RFC3339 or YYYY-MM-DD)"
// @Param        sort            query     string  false  "Sort field"  Enums(relevance, name, size, uploaded_at, file_type, extension)
// @Param        order           query     string  false  "Sort order"  Enums(asc, desc)
// @Param        limit           query     int     false  "Page size"  minimum(1)  maximum(100)  default(20)
// @Param        offset          query     int     false  "Offset"  minimum(0)  default(0)
// @Success      200             {object}  ResponseSearchFiles
// @Failure      400             {object}  api.ApiErrorResponse
// @Failure      401             {object}  api.ApiErrorResponse
// @Failure      500             {object}  api.ApiErrorResponse
// @Router       /search/files [get]
func (e *Entity) SearchFiles(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	ownerID := uid
	pathPrefix := ""
	if rawFolderID := strings.TrimSpace(c.Query("folder_id")); rawFolderID != "" {
		folderID, err := strconv.ParseInt(rawFolderID, 10, 64)
		if err != nil || folderID <= 0 {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		folder, err := e.nodes.GetNode(c.Context(), folderID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return api.Error(c, fiber.StatusNotFound, ErrFolderNotFound)
			}
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetFolder)
		}
		if folder.DeletedAt.Valid || folder.Kind == nodes.NodeKindFile {
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidFolder)
		}
		allowed, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: folderID, UserID: uid})
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetFolder)
		}
		if !allowed {
			return api.Error(c, fiber.StatusForbidden, ErrFolderNotAllowed)
		}
		ownerID = folder.OwnerID
		pathPrefix = folder.Path + "."
	}

	text := strings.TrimSpace(c.Query("q"))
	fileType := strings.ToLower(strings.TrimSpace(c.Query("file_type")))
	extension := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Query("extension")), "."))
	mimeType := strings.ToLower(strings.TrimSpace(c.Query("mime_type")))

	minSize, err := optionalInt64(c.Query("min_size"))
	if err != nil || (minSize != nil && *minSize < 0) {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	maxSize, err := optionalInt64(c.Query("max_size"))
	if err != nil || (maxSize != nil && *maxSize < 0) {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if minSize != nil && maxSize != nil && *minSize > *maxSize {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}

	uploadedAfter, err := optionalTime(c.Query("uploaded_after"))
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidDateRange)
	}
	uploadedBefore, err := optionalTime(c.Query("uploaded_before"))
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidDateRange)
	}
	if uploadedAfter != nil && uploadedBefore != nil && uploadedAfter.After(*uploadedBefore) {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidDateRange)
	}

	sortField := searchengine.SortField(strings.ToLower(strings.TrimSpace(c.Query("sort"))))
	if sortField == "" {
		if text != "" {
			sortField = searchengine.SortRelevance
		} else {
			sortField = searchengine.SortUploadedAt
		}
	}
	switch sortField {
	case searchengine.SortRelevance,
		searchengine.SortName,
		searchengine.SortSize,
		searchengine.SortUploadedAt,
		searchengine.SortFileType,
		searchengine.SortExtension:
	default:
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidSort)
	}

	order := searchengine.SortOrder(strings.ToLower(strings.TrimSpace(c.Query("order"))))
	if order == "" {
		order = searchengine.SortDesc
	}
	if order != searchengine.SortAsc && order != searchengine.SortDesc {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidSortOrder)
	}

	limit, err := queryInt(c, "limit", 20)
	if err != nil || limit < 1 || limit > 100 {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidPagination)
	}
	offset, err := queryInt(c, "offset", 0)
	if err != nil || offset < 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidPagination)
	}

	query := searchengine.Query{
		Text: text,
		Filter: searchengine.FileFilter{
			OwnerID:        ownerID,
			PathPrefix:     pathPrefix,
			FileType:       fileType,
			Extension:      extension,
			MimeType:       mimeType,
			MinSize:        minSize,
			MaxSize:        maxSize,
			UploadedAfter:  uploadedAfter,
			UploadedBefore: uploadedBefore,
		},
		Sort:   sortField,
		Order:  order,
		Limit:  limit,
		Offset: offset,
	}
	load := func(ctx context.Context) (searchengine.Result, error) {
		return e.search.Search(ctx, query)
	}
	var result searchengine.Result
	if e.cache != nil {
		raw, _ := json.Marshal(query)
		version := e.cache.Version(c.Context(), cache.SearchIndexVersionKey)
		key := fmt.Sprintf("search:lexical:%d:%d:%s", version, uid, cache.HashString(string(raw)))
		result, err = cache.GetOrLoad(c.Context(), e.cache, key, 15*time.Second, load)
	} else {
		result, err = load(c.Context())
	}
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToSearch)
	}

	hitIDs := make([]int64, 0, len(result.Hits))
	for _, hit := range result.Hits {
		hitIDs = append(hitIDs, hit.Document.FileID)
	}
	statuses := make(map[int64]string, len(hitIDs))
	if len(hitIDs) > 0 {
		if rows, err := e.nodes.GetNodeIndexStatusesByIDs(c.Context(), hitIDs); err == nil {
			for _, row := range rows {
				statuses[row.ID] = row.IndexStatus
			}
		}
	}
	items := make([]SearchFileItem, 0, len(result.Hits))
	for _, hit := range result.Hits {
		doc := hit.Document
		items = append(items, SearchFileItem{
			ID:          doc.FileID,
			Name:        doc.Name,
			FileType:    doc.FileType,
			Extension:   doc.Extension,
			MimeType:    doc.MimeType,
			SizeBytes:   doc.SizeBytes,
			IndexStatus: statuses[doc.FileID],
			UploadedAt:  doc.UploadedAt,
			Description: snippet(doc.Description, 280),
			Score:       hit.Score,
		})
	}
	return c.JSON(ResponseSearchFiles{
		Items:  items,
		Total:  result.Total,
		TookMS: result.TookMS,
	})
}

// AISearchFiles searches files semantically using embeddings and Qdrant
// @ID aiSearchFiles
// @Summary      Semantic file search
// @Description  Searches the current user's ingested files using natural-language similarity from embeddings stored in Qdrant.
// @Tags         search
// @Produce      json
// @Param        q         query     string  true   "Natural language query or file description"
// @Param        folder_id query     string  false  "Folder id to search inside, including all subfolders"
// @Param        file_id   query     string  false  "File id to restrict the search to one file"
// @Param        limit     query     int     false  "Maximum number of files"  minimum(1)  maximum(50)  default(10)
// @Success      200       {object}  ResponseSearchFiles
// @Failure      400       {object}  api.ApiErrorResponse
// @Failure      401       {object}  api.ApiErrorResponse
// @Failure      403       {object}  api.ApiErrorResponse
// @Failure      404       {object}  api.ApiErrorResponse
// @Failure      500       {object}  api.ApiErrorResponse
// @Failure      503       {object}  api.ApiErrorResponse
// @Router       /search/ai [get]
func (e *Entity) AISearchFiles(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	text := strings.TrimSpace(c.Query("q"))
	if text == "" {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	limit, err := queryInt(c, "limit", 10)
	if err != nil || limit < 1 || limit > 50 {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidPagination)
	}

	var fileID *int64
	if rawFileID := strings.TrimSpace(c.Query("file_id")); rawFileID != "" {
		id, err := strconv.ParseInt(rawFileID, 10, 64)
		if err != nil || id <= 0 {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		fileID = &id
	}
	var folderID *int64
	if rawFolderID := strings.TrimSpace(c.Query("folder_id")); rawFolderID != "" {
		id, err := strconv.ParseInt(rawFolderID, 10, 64)
		if err != nil || id <= 0 {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		folderID = &id
	}

	result, err := e.aiSearch.Search(c.Context(), filesearch.Request{
		UserID:   uid,
		Query:    text,
		FolderID: folderID,
		FileID:   fileID,
		Limit:    limit,
	})
	if err != nil {
		switch {
		case errors.Is(err, filesearch.ErrBadRequest):
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		case errors.Is(err, filesearch.ErrFolderNotFound):
			return api.Error(c, fiber.StatusNotFound, ErrFolderNotFound)
		case errors.Is(err, filesearch.ErrInvalidFolder):
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidFolder)
		case errors.Is(err, filesearch.ErrFolderNotAllowed):
			return api.Error(c, fiber.StatusForbidden, ErrFolderNotAllowed)
		case errors.Is(err, filesearch.ErrFileNotFound):
			return api.Error(c, fiber.StatusNotFound, ErrFileNotFound)
		case errors.Is(err, filesearch.ErrFileNotAllowed):
			return api.Error(c, fiber.StatusForbidden, ErrFileNotAllowed)
		case errors.Is(err, filesearch.ErrAIUnavailable):
			return api.Error(c, fiber.StatusServiceUnavailable, ErrAIUnavailable)
		case errors.Is(err, filesearch.ErrUnableToEmbed):
			return api.Error(c, fiber.StatusServiceUnavailable, ErrUnableToEmbed)
		default:
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToSearch)
		}
	}

	items := make([]SearchFileItem, 0, len(result.Items))
	for _, file := range result.Items {
		items = append(items, SearchFileItem{
			ID:          file.ID,
			Name:        file.Name,
			FileType:    file.FileType,
			Extension:   file.Extension,
			MimeType:    file.MimeType,
			SizeBytes:   file.SizeBytes,
			IndexStatus: file.IndexStatus,
			UploadedAt:  file.UploadedAt,
			Score:       file.Score,
		})
	}
	return c.JSON(ResponseSearchFiles{
		Items:  items,
		Total:  result.Total,
		TookMS: result.TookMS,
	})
}

func optionalInt64(value string) (*int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func optionalTime(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return &parsed, nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func queryInt(c fiber.Ctx, name string, fallback int) (int, error) {
	value := strings.TrimSpace(c.Query(name))
	if value == "" {
		return fallback, nil
	}
	return strconv.Atoi(value)
}

func snippet(value string, maxRunes int) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes]) + "..."
}
