package files

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/metadata"
	"github.com/gofiber/fiber/v3"
)

type FileMetadataBasic struct {
	Name             string     `json:"name" example:"IMG_1234.HEIC"`
	Kind             string     `json:"kind" enums:"image,video,audio,pdf,document,spreadsheet,presentation,archive,text,svg,other" example:"image"`
	Extension        string     `json:"extension,omitempty" example:"heic"`
	SizeBytes        int64      `json:"size_bytes" example:"4820193"`
	MimeType         string     `json:"mime_type" example:"image/heic"`
	SHA256           string     `json:"sha256,omitempty"`
	VersionID        int64      `json:"version_id,string" swaggertype:"string" example:"7284105132478210048"`
	VersionNumber    int32      `json:"version_number" example:"1"`
	IndexStatus      string     `json:"index_status,omitempty" enums:"pending,processing,indexed,skipped,failed" example:"indexed"`
	ModifiedAt       *time.Time `json:"modified_at,omitempty" swaggertype:"string" format:"date-time"`
	VersionCreatedAt *time.Time `json:"version_created_at,omitempty" swaggertype:"string" format:"date-time"`
}

type FileMetadataResponse struct {
	NodeID           int64             `json:"node_id,string" swaggertype:"string" example:"7284105132478210048"`
	VersionID        int64             `json:"version_id,string" swaggertype:"string" example:"7284105132478210048"`
	Status           string            `json:"status" enums:"none,pending,processing,ready,failed,unsupported" example:"ready"`
	Stale            bool              `json:"stale"`
	CanRefresh       bool              `json:"can_refresh"`
	Basic            FileMetadataBasic `json:"basic"`
	Metadata         json.RawMessage   `json:"metadata" swaggertype:"object"`
	Error            string            `json:"error,omitempty"`
	ExtractedAt      *time.Time        `json:"extracted_at,omitempty" swaggertype:"string" format:"date-time"`
	UpdatedAt        *time.Time        `json:"updated_at,omitempty" swaggertype:"string" format:"date-time"`
	ExtractorVersion int               `json:"extractor_version,omitempty"`
}

func toFileMetadataResponse(resp *metadata.Response) FileMetadataResponse {
	raw := resp.Metadata
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	return FileMetadataResponse{
		NodeID:     resp.NodeID,
		VersionID:  resp.VersionID,
		Status:     resp.Status,
		Stale:      resp.Stale,
		CanRefresh: resp.CanRefresh,
		Basic: FileMetadataBasic{
			Name:             resp.Basic.Name,
			Kind:             resp.Basic.Kind,
			Extension:        resp.Basic.Extension,
			SizeBytes:        resp.Basic.SizeBytes,
			MimeType:         resp.Basic.MimeType,
			SHA256:           resp.Basic.SHA256,
			VersionID:        resp.Basic.VersionID,
			VersionNumber:    resp.Basic.VersionNumber,
			IndexStatus:      resp.Basic.IndexStatus,
			ModifiedAt:       resp.Basic.ModifiedAt,
			VersionCreatedAt: resp.Basic.VersionCreatedAt,
		},
		Metadata:         json.RawMessage(raw),
		Error:            resp.Error,
		ExtractedAt:      resp.ExtractedAt,
		UpdatedAt:        resp.UpdatedAt,
		ExtractorVersion: resp.ExtractorVersion,
	}
}

// GetFileMetadata returns basic file information and extracted metadata
// @ID getFileMetadata
// @Summary      Get file metadata
// @Description  Returns basic file information and normalized metadata extracted from the current file version. Requires authenticated read access; metadata is not exposed through public share links.
// @Tags         files
// @Produce      json
// @Param        id   path      string  true  "File id"
// @Success      200  {object}  FileMetadataResponse
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /files/nodes/{id}/metadata [get]
func (e *Entity) GetFileMetadata(c fiber.Ctx) error {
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
	if e.meta == nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrMetadataUnavailable)
	}
	resp, err := e.meta.Get(c.Context(), id)
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetMetadata)
	}
	canWrite, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	resp.CanRefresh = canWrite
	return c.JSON(toFileMetadataResponse(resp))
}

// RefreshFileMetadata queues metadata extraction for the current file version
// @ID refreshFileMetadata
// @Summary      Refresh file metadata
// @Description  Queues metadata extraction for the current file version. Requires write access. Existing metadata is kept while the refresh is pending, and the call is idempotent while extraction is already queued or running.
// @Tags         files
// @Produce      json
// @Param        id   path      string  true  "File id"
// @Success      202  {object}  FileMetadataResponse
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /files/nodes/{id}/metadata/refresh [post]
func (e *Entity) RefreshFileMetadata(c fiber.Ctx) error {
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
	canWrite, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !canWrite {
		return api.Error(c, fiber.StatusForbidden, ErrAccessDenied)
	}
	if e.meta == nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrMetadataUnavailable)
	}
	if _, err := e.meta.Refresh(c.Context(), id); err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRefreshMetadata)
	}
	resp, err := e.meta.Get(c.Context(), id)
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetMetadata)
	}
	resp.CanRefresh = true
	return c.Status(fiber.StatusAccepted).JSON(toFileMetadataResponse(resp))
}
