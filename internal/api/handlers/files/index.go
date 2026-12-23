package files

import (
	"errors"
	"log/slog"
	"strconv"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// IndexFile queues a file for AI embedding ingestion
// @ID indexFile
// @Summary      Reindex file for AI Search
// @Description  Queues the file for embedding ingestion into the AI search index and sets its AI status to pending.
// @Tags         files
// @Produce      json
// @Param        id   path      string  true  "File id"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /files/nodes/{id}/index [post]
func (e *Entity) IndexFile(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	if e.admin != nil {
		settings, err := e.admin.GetSettings(c.Context())
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToIndexFile)
		}
		if !settings.AI.Enabled {
			return api.Error(c, fiber.StatusConflict, "AI indexing is disabled")
		}
	}
	id, err := idParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}

	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
	}
	if node.DeletedAt.Valid || node.Kind != nodes.NodeKindFile {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	allowed, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !allowed {
		return api.Error(c, fiber.StatusForbidden, ErrAccessDenied)
	}
	policy, err := e.policyFor(c.Context(), e.files, id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetPolicy)
	}
	if policy.Mode == files.IngestModeOff {
		return api.Error(c, fiber.StatusConflict, "AI indexing is disabled for this folder")
	}

	var eventID int64
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		q := e.files.WithTx(tx)
		if err := q.MarkFileIndexPending(c.Context(), id); err != nil {
			return err
		}
		ev, err := q.UpsertFileIngestEvent(c.Context(), id)
		if err != nil {
			return err
		}
		eventID = ev
		return nil
	})
	if err != nil {
		slog.Error("unable to queue file indexing", slog.Int64("node_id", id), slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToIndexFile)
	}
	if e.ingestQueue != nil && eventID != 0 {
		if err := e.ingestQueue.Enqueue(c.Context(), strconv.FormatInt(eventID, 10)); err != nil {
			slog.Warn("unable to enqueue ingestion task", slog.Int64("event_id", eventID), slog.String("error", err.Error()))
		}
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ReindexFiles queues all active files for AI embedding ingestion
// @ID reindexFiles
// @Summary      Reindex all files for AI Search
// @Description  Queues all active files owned by the current user for embedding ingestion and resets their AI status to pending.
// @Tags         files
// @Produce      json
// @Success      204
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /files/index [post]
func (e *Entity) ReindexFiles(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	if e.admin != nil {
		settings, err := e.admin.GetSettings(c.Context())
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToIndexFile)
		}
		if !settings.AI.Enabled {
			return api.Error(c, fiber.StatusConflict, "AI indexing is disabled")
		}
	}
	root, err := e.nodes.GetRootNode(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToIndexFile)
	}

	var eventIDs []int64
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		fdb := e.files.WithTx(tx)
		ndb := e.nodes.WithTx(tx)
		if err := fdb.MarkUserFilesIndexPending(c.Context(), uid); err != nil {
			return err
		}
		events, err := ndb.UpsertSubtreeFileIngestEvents(c.Context(), root.Path)
		if err != nil {
			return err
		}
		eventIDs = events
		return nil
	})
	if err != nil {
		slog.Error("unable to queue workspace reindex", slog.Int64("owner_id", uid), slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToIndexFile)
	}
	if e.ingestQueue != nil {
		for _, eventID := range eventIDs {
			if err := e.ingestQueue.Enqueue(c.Context(), strconv.FormatInt(eventID, 10)); err != nil {
				slog.Warn("unable to enqueue ingestion task", slog.Int64("event_id", eventID), slog.String("error", err.Error()))
			}
		}
	}
	return c.SendStatus(fiber.StatusNoContent)
}
