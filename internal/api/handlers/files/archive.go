package files

import (
	"context"
	"errors"
	"log/slog"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
)

type ArchiveEntry struct {
	Path      string `json:"path" example:"docs/readme.md"`
	Name      string `json:"name" example:"readme.md"`
	Kind      string `json:"kind" enums:"file,folder" example:"file"`
	SizeBytes int64  `json:"size_bytes,omitempty" example:"1234"`
}

type ArchiveStructureResponse struct {
	Format      string         `json:"format" example:"zip"`
	FileCount   int            `json:"file_count" example:"12"`
	FolderCount int            `json:"folder_count" example:"3"`
	TotalBytes  int64          `json:"total_bytes" example:"1048576"`
	Truncated   bool           `json:"truncated"`
	Entries     []ArchiveEntry `json:"entries"`
}

// GetArchiveStructure returns the file/folder tree of an archive without downloading its contents
// @ID getFileArchiveStructure
// @Summary      Get archive structure
// @Description  Reads the archive index using ranged storage requests and returns the folder/file tree. Supported for ZIP, TAR, RAR and 7z archives.
// @Tags         files
// @Produce      json
// @Param        id   path      string  true  "File id"
// @Success      200  {object}  ArchiveStructureResponse
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      422  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Failure      504  {object}  api.ApiErrorResponse
// @Router       /files/nodes/{id}/archive [get]
func (e *Entity) GetArchiveStructure(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := idParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}
	allowed, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !allowed {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	if node.Kind != nodes.NodeKindFile || node.CurrentVersionID == nil || node.DeletedAt.Valid {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	blob, err := e.files.GetNodeBlob(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	format := archivepkg.DetectFormat(node.Name, blob.MimeType)
	if format == "" {
		return api.Error(c, fiber.StatusUnprocessableEntity, ErrArchiveUnsupported)
	}
	structure, err := e.archives.Structure(c.Context(), blob.S3Key, format)
	if err != nil {
		switch {
		case errors.Is(err, archivepkg.ErrEmpty):
			return c.JSON(ArchiveStructureResponse{
				Format:  format,
				Entries: []ArchiveEntry{},
			})
		case errors.Is(err, archivepkg.ErrUnsupported), errors.Is(err, archivepkg.ErrRangeUnsupported):
			return api.Error(c, fiber.StatusUnprocessableEntity, ErrArchiveUnsupported)
		case errors.Is(err, archivepkg.ErrEncrypted):
			return api.Error(c, fiber.StatusUnprocessableEntity, ErrArchiveEncrypted)
		case errors.Is(err, archivepkg.ErrMultiVolume):
			return api.Error(c, fiber.StatusUnprocessableEntity, ErrArchiveMultiVolume)
		case errors.Is(err, archivepkg.ErrLimitExceeded):
			return api.Error(c, fiber.StatusUnprocessableEntity, ErrArchiveLimitExceeded)
		case errors.Is(err, archivepkg.ErrInvalid):
			return api.Error(c, fiber.StatusUnprocessableEntity, ErrArchiveInvalid)
		case errors.Is(err, context.DeadlineExceeded):
			return api.Error(c, fiber.StatusGatewayTimeout, ErrArchiveTimeout)
		default:
			slog.Warn("unable to read archive structure", slog.Int64("node_id", id), slog.String("error", err.Error()))
			return api.Error(c, fiber.StatusInternalServerError, ErrArchiveUnavailable)
		}
	}
	response := ArchiveStructureResponse{
		Format:      structure.Format,
		FileCount:   structure.FileCount,
		FolderCount: structure.FolderCount,
		TotalBytes:  structure.TotalBytes,
		Truncated:   structure.Truncated,
		Entries:     make([]ArchiveEntry, 0, len(structure.Entries)),
	}
	for _, entry := range structure.Entries {
		response.Entries = append(response.Entries, ArchiveEntry{
			Path:      entry.Path,
			Name:      entry.Name,
			Kind:      entry.Kind,
			SizeBytes: entry.SizeBytes,
		})
	}
	return c.JSON(response)
}
