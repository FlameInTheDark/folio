package nodes

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
)

// ListTrash returns trashed files and folders for the current user
// @ID listTrash
// @Summary      List trashed items
// @Description  Returns trashed files and folders owned by the current user, newest deleted first.
// @Tags         nodes
// @Produce      json
// @Param        limit  query     int     false  "Page size"  minimum(1)  maximum(200)  default(100)
// @Param        cursor query     string  false  "Opaque cursor from next_cursor of the previous response"
// @Success      200    {object}  ResponseTrashListing
// @Failure      400    {object}  api.ApiErrorResponse
// @Failure      401    {object}  api.ApiErrorResponse
// @Failure      500    {object}  api.ApiErrorResponse
// @Router       /nodes/trash [get]
func (e *Entity) ListTrash(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	limit := 100
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		limit = parsed
	}

	afterDeleted := pgconv.Timestamptz(time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC))
	afterID := int64(math.MaxInt64)
	if raw := strings.TrimSpace(c.Query("cursor")); raw != "" {
		if len(raw) > 512 {
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidCursor)
		}
		cursor, err := decodeTrashCursor(raw)
		if err != nil {
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidCursor)
		}
		afterDeleted = pgconv.Timestamptz(cursor.DeletedAt)
		afterID = cursor.ID
	}

	rows, err := e.drive.ListTrash(c.Context(), nodes.ListTrashParams{
		OwnerID:      uid,
		AfterDeleted: afterDeleted,
		AfterID:      afterID,
		PageSize:     int32(limit + 1),
	})
	if err != nil {
		return writeDriveError(c, err)
	}

	nextCursor := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		nextCursor = TrashCursor{DeletedAt: last.DeletedAt.Time, ID: last.ID}.Encode()
	}

	items := make([]TrashItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, trashItemFromRow(row))
	}
	return c.JSON(ResponseTrashListing{Items: items, NextCursor: nextCursor})
}

// TrashNodes moves nodes to trash
// @ID trashNodes
// @Summary      Move nodes to trash
// @Description  Soft-deletes the specified files and folders, including their contents, so they can be restored later.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        request body RequestNodeIDs true "Node IDs"
// @Success      204
// @Failure      400    {object}  api.ApiErrorResponse
// @Failure      401    {object}  api.ApiErrorResponse
// @Failure      403    {object}  api.ApiErrorResponse
// @Failure      404    {object}  api.ApiErrorResponse
// @Failure      500    {object}  api.ApiErrorResponse
// @Router       /nodes/trash [post]
func (e *Entity) TrashNodes(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	ids, err := parseNodeRequest(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	if err := e.drive.TrashNodes(c.Context(), uid, ids); err != nil {
		return writeDriveError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// RestoreNodes restores nodes from trash
// @ID restoreNodes
// @Summary      Restore nodes from trash
// @Description  Restores the specified trashed files and folders, including the contents deleted together with them.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        request body RequestNodeIDs true "Node IDs"
// @Success      204
// @Failure      400    {object}  api.ApiErrorResponse
// @Failure      401    {object}  api.ApiErrorResponse
// @Failure      403    {object}  api.ApiErrorResponse
// @Failure      404    {object}  api.ApiErrorResponse
// @Failure      409    {object}  api.ApiErrorResponse
// @Failure      500    {object}  api.ApiErrorResponse
// @Router       /nodes/trash/restore [post]
func (e *Entity) RestoreNodes(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	ids, err := parseNodeRequest(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	if err := e.drive.RestoreNodes(c.Context(), uid, ids); err != nil {
		return writeDriveError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// PurgeNodes permanently deletes nodes
// @ID purgeNodes
// @Summary      Permanently delete nodes
// @Description  Permanently deletes trashed files and folders, their versions, stored objects and search index entries.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        request body RequestNodeIDs true "Node IDs"
// @Success      204
// @Failure      400    {object}  api.ApiErrorResponse
// @Failure      401    {object}  api.ApiErrorResponse
// @Failure      403    {object}  api.ApiErrorResponse
// @Failure      500    {object}  api.ApiErrorResponse
// @Router       /nodes/trash/purge [post]
func (e *Entity) PurgeNodes(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	ids, err := parseNodeRequest(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	if err := e.drive.PurgeNodes(c.Context(), uid, ids); err != nil {
		return writeDriveError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
