package nodes

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const maxDescriptionRunes = 8000

func (e *Entity) ownFileNode(ctx context.Context, uid, id int64) (nodes.Node, int, string) {
	node, err := e.nodes.GetNode(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, fiber.StatusNotFound, ErrNotFound
		}
		return nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToGetNode
	}
	if node.DeletedAt.Valid {
		return nodes.Node{}, fiber.StatusNotFound, ErrNotFound
	}
	if node.Kind != nodes.NodeKindFile {
		return nodes.Node{}, fiber.StatusBadRequest, ErrNotAFile
	}
	if node.OwnerID != uid {
		return nodes.Node{}, fiber.StatusForbidden, ErrWriteNotAllowed
	}
	return node, 0, ""
}

func (e *Entity) readableFileNode(ctx context.Context, uid, id int64) (nodes.Node, int, string) {
	node, status, message := e.readableNode(ctx, uid, id)
	if status != 0 {
		return nodes.Node{}, status, message
	}
	if node.Kind != nodes.NodeKindFile {
		return nodes.Node{}, fiber.StatusBadRequest, ErrNotAFile
	}
	return node, 0, ""
}

func timePtr(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

func descriptionView(node nodes.Node, desc files.FileDescription, canEdit bool, exists bool) FileDescription {
	view := FileDescription{
		NodeID:      node.ID,
		CanEdit:     canEdit,
		AIStatus:    "none",
		AIEdited:    desc.AiEdited,
		AIDismissed: desc.AiDismissed,
	}
	if !exists {
		return view
	}
	view.UserDescription = desc.UserDescription
	view.UserDescriptionUpdatedAt = timePtr(desc.UserDescriptionUpdatedAt)
	if desc.AiVersionID != nil && node.CurrentVersionID != nil && *desc.AiVersionID == *node.CurrentVersionID {
		view.AIDescription = desc.AiDescription
		view.AIStatus = desc.AiStatus
		if view.AIStatus == "" {
			view.AIStatus = "none"
		}
		view.AIError = desc.AiError
		view.AIModel = desc.AiModel
		view.AIGeneratedAt = timePtr(desc.AiGeneratedAt)
	}
	return view
}

func (e *Entity) loadDescriptionResponse(ctx context.Context, node nodes.Node, uid int64) (FileDescription, error) {
	desc, err := e.files.GetFileDescription(ctx, node.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return descriptionView(node, files.FileDescription{}, node.OwnerID == uid, false), nil
		}
		return FileDescription{}, err
	}
	return descriptionView(node, desc, node.OwnerID == uid, true), nil
}

func (e *Entity) queueDescriptionRefresh(ctx context.Context, nodeID int64) {
	var indexEventID, ingestEventID int64
	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		q := e.files.WithTx(tx)
		indexID, err := q.UpsertFileIndexEvent(ctx, nodeID)
		if err != nil {
			return err
		}
		ingestID, err := q.UpsertFileIngestEvent(ctx, nodeID)
		if err != nil {
			return err
		}
		indexEventID, ingestEventID = indexID, ingestID
		return nil
	})
	if err != nil {
		slog.Warn("unable to queue description reindex", slog.Int64("node_id", nodeID), slog.String("error", err.Error()))
		return
	}
	if e.queue != nil && indexEventID != 0 {
		if err := e.queue.Enqueue(ctx, strconv.FormatInt(indexEventID, 10)); err != nil {
			slog.Warn("unable to enqueue search event", slog.Int64("event_id", indexEventID), slog.String("error", err.Error()))
		}
	}
	if e.ingestQueue != nil && ingestEventID != 0 {
		if err := e.ingestQueue.Enqueue(ctx, strconv.FormatInt(ingestEventID, 10)); err != nil {
			slog.Warn("unable to enqueue ingest event", slog.Int64("event_id", ingestEventID), slog.String("error", err.Error()))
		}
	}
}

func parseDescriptionText(c fiber.Ctx, required bool) (string, string, bool) {
	param := new(RequestDescriptionText)
	if err := c.Bind().Body(param); err != nil {
		return "", ErrBadRequest, false
	}
	text := strings.TrimSpace(param.Text)
	if required && text == "" {
		return "", ErrDescriptionRequired, false
	}
	if utf8.RuneCountInString(text) > maxDescriptionRunes {
		return "", ErrDescriptionTooLong, false
	}
	return text, "", true
}

// GetFileDescription returns user and AI descriptions for a file
// @ID getFileDescription
// @Summary      Get file description
// @Description  Returns the user-authored description and AI description metadata for a file the caller can read.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "File id"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description [get]
func (e *Entity) GetFileDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.readableFileNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	view, err := e.loadDescriptionResponse(c.Context(), node, uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(view)
}

// UpdateUserDescription updates the owner-authored description
// @ID updateUserDescription
// @Summary      Update user description
// @Description  Sets or clears the owner's custom description for a file.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        id      path string                 true "File id"
// @Param        request body RequestDescriptionText true "Description text"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/user [put]
func (e *Entity) UpdateUserDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.ownFileNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	text, message, ok := parseDescriptionText(c, false)
	if !ok {
		return api.Error(c, fiber.StatusBadRequest, message)
	}
	if err := e.files.UpsertUserDescription(c.Context(), files.UpsertUserDescriptionParams{NodeID: id, Text: text, UserID: uid}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	e.queueDescriptionRefresh(c.Context(), id)
	view, err := e.loadDescriptionResponse(c.Context(), node, uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(view)
}

// EditAIDescription edits the generated description manually
// @ID editAIDescription
// @Summary      Edit AI description
// @Description  Manually edits the AI-generated description for a file and keeps it marked as edited.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        id      path string                 true "File id"
// @Param        request body RequestDescriptionText true "Description text"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      409 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/ai [put]
func (e *Entity) EditAIDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.ownFileNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	text, message, ok := parseDescriptionText(c, true)
	if !ok {
		return api.Error(c, fiber.StatusBadRequest, message)
	}
	if node.CurrentVersionID == nil {
		return api.Error(c, fiber.StatusConflict, ErrDescriptionRequired)
	}
	if err := e.files.EditAIDescription(c.Context(), files.EditAIDescriptionParams{NodeID: id, Text: text, VersionID: *node.CurrentVersionID}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	e.queueDescriptionRefresh(c.Context(), id)
	view, err := e.loadDescriptionResponse(c.Context(), node, uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(view)
}

// DeleteAIDescription deletes the generated description
// @ID deleteAIDescription
// @Summary      Delete AI description
// @Description  Deletes the AI-generated description and prevents automatic regeneration until explicitly regenerated.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "File id"
// @Success      200 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/ai [delete]
func (e *Entity) DeleteAIDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.ownFileNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	if err := e.files.DeleteAIDescription(c.Context(), id); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	e.queueDescriptionRefresh(c.Context(), id)
	view, err := e.loadDescriptionResponse(c.Context(), node, uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(view)
}

// RegenerateAIDescription queues manual generation
// @ID regenerateAIDescription
// @Summary      Generate AI description
// @Description  Queues the AI description generation for the current file version.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "File id"
// @Success      202 {object} FileDescription
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      409 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/description/ai/regenerate [post]
func (e *Entity) RegenerateAIDescription(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.ownFileNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	if e.admin != nil {
		settings, err := e.admin.GetSettings(c.Context())
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
		}
		if !settings.AI.Enabled || settings.AI.DescriptionsDisabled {
			return api.Error(c, fiber.StatusConflict, ErrAIUnavailable)
		}
		if runtime := e.admin.Runtime(); runtime != nil {
			status, statusErr := runtime.Status(c.Context())
			if statusErr != nil {
				return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
			}
			if !status.Enabled || !status.EmbeddingAvailable || !status.ChatAvailable {
				return api.Error(c, fiber.StatusConflict, ErrAIUnavailable)
			}
		}
	}
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		q := e.files.WithTx(tx)
		if err := q.ClearAIDescriptionForRegenerate(c.Context(), id); err != nil {
			return err
		}
		return q.ForceVersionDescription(c.Context(), id)
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	node, err = e.nodes.GetNode(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	view, err := e.loadDescriptionResponse(c.Context(), node, uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	e.queueDescriptionRefresh(c.Context(), id)
	return c.Status(fiber.StatusAccepted).JSON(view)
}
