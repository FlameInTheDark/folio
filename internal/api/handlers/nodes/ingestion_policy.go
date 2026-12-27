package nodes

import (
	"errors"
	"log/slog"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// GetIngestionPolicy returns the effective folder ingestion policy
// @ID getIngestionPolicy
// @Summary      Get folder ingestion policy
// @Description  Returns folder-level indexing and AI description overrides together with the effective inherited values.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "Folder id"
// @Success      200 {object} IngestionPolicy
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/ingestion-policy [get]
func (e *Entity) GetIngestionPolicy(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.readablePolicyNode(c, uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	view, err := e.policyResponse(c, uid, node)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(view)
}

// UpdateIngestionPolicy updates the folder ingestion policy
// @ID updateIngestionPolicy
// @Summary      Update folder ingestion policy
// @Description  Updates indexing mode, AI description, and automatic update-reingest overrides for an owned folder. Optionally queues reindexing for existing files in the folder.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        id      path string                         true "Folder id"
// @Param        request body RequestUpdateIngestionPolicy   true "Folder ingestion settings"
// @Success      200 {object} IngestionPolicy
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/ingestion-policy [put]
func (e *Entity) UpdateIngestionPolicy(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	if node.DeletedAt.Valid {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	if node.Kind != nodes.NodeKindFolder && node.Kind != nodes.NodeKindRoot {
		return api.Error(c, fiber.StatusBadRequest, ErrNotAFolder)
	}
	if node.OwnerID != uid {
		return api.Error(c, fiber.StatusForbidden, ErrWriteNotAllowed)
	}
	param := new(RequestUpdateIngestionPolicy)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	mode, ok := parseIngestMode(param.Mode)
	if !ok {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidIngestMode)
	}
	if err := e.files.UpsertFolderPolicy(c.Context(), files.UpsertFolderPolicyParams{
		NodeID: id, Mode: mode, GenerateDescriptions: param.GenerateDescriptions,
		ReingestOnUpdate: param.ReingestOnUpdate,
	}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	if param.ApplyToExisting {
		var indexEvents, ingestEvents []int64
		err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
			fq := e.files.WithTx(tx)
			if err := fq.ResetSubtreeDescriptionOverrides(c.Context(), node.Path); err != nil {
				return err
			}
			nq := e.nodes.WithTx(tx)
			var err error
			indexEvents, err = nq.UpsertSubtreeFileIndexEvents(c.Context(), node.Path)
			if err != nil {
				return err
			}
			ingestEvents, err = nq.UpsertSubtreeFileIngestEvents(c.Context(), node.Path)
			if err != nil {
				return err
			}
			return nil
		})
		if err != nil {
			slog.Error("unable to queue folder policy reindex", slog.Int64("node_id", id), slog.String("error", err.Error()))
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
		}
		e.enqueueSearchEvents(c.Context(), indexEvents)
		e.enqueueIngestEvents(c.Context(), ingestEvents)
	}
	node, _ = e.nodes.GetNode(c.Context(), id)
	view, err := e.policyResponse(c, uid, node)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(view)
}
