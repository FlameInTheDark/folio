package nodes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const defaultTrashRetentionDays = 30

type TrashCursor struct {
	DeletedAt time.Time `json:"d"`
	ID        int64     `json:"i"`
}

func (c TrashCursor) Encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeTrashCursor(raw string) (*TrashCursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	var c TrashCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.ID < 0 || c.DeletedAt.IsZero() {
		return nil, errors.New("invalid trash cursor")
	}
	return &c, nil
}

func timestamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func trashItemFromRow(row nodes.ListTrashRow) TrashItem {
	return TrashItem{
		ID:         row.ID,
		Kind:       string(row.Kind),
		Name:       row.Name,
		SizeBytes:  valueOrZero(row.SizeBytes),
		MimeType:   valueOrEmpty(row.MimeType),
		ModifiedAt: row.ModifiedAt.Time,
		HasACL:     row.HasAcl,
		Icon:       row.Icon,
		Color:      row.Color,
		DeletedAt:  row.DeletedAt.Time,
		PurgeAfter: row.PurgeAfter.Time,
	}
}

func (e *Entity) ownedNode(ctx context.Context, userID, id int64) (nodes.Node, int, string) {
	n, err := e.nodes.GetNode(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, fiber.StatusNotFound, ErrNotFound
		}
		return nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToGetNode
	}
	if n.OwnerID != userID {
		return nodes.Node{}, fiber.StatusForbidden, ErrWriteNotAllowed
	}
	if n.Kind == nodes.NodeKindRoot {
		return nodes.Node{}, fiber.StatusBadRequest, ErrCannotTrashRoot
	}
	return n, 0, ""
}

func parseNodeRequest(c fiber.Ctx) ([]int64, error) {
	param := new(RequestNodeIDs)
	if err := c.Bind().Body(param); err != nil {
		return nil, errors.New(ErrBadRequest)
	}
	ids, err := parseNodeIDs(param.IDs)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, errors.New(ErrBadRequest)
	}
	return ids, nil
}

func (e *Entity) enqueueEvents(ctx context.Context, q queue.Queue, eventIDs []int64) {
	if q == nil || len(eventIDs) == 0 {
		return
	}
	seen := make(map[int64]struct{}, len(eventIDs))
	for _, id := range eventIDs {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		if err := q.Enqueue(ctx, strconv.FormatInt(id, 10)); err != nil {
			slog.Warn("unable to enqueue task", slog.Int64("event_id", id), slog.String("error", err.Error()))
		}
	}
}

func (e *Entity) enqueueSearchEvents(ctx context.Context, eventIDs []int64) {
	e.enqueueEvents(ctx, e.queue, eventIDs)
}

func (e *Entity) enqueueIngestEvents(ctx context.Context, eventIDs []int64) {
	e.enqueueEvents(ctx, e.ingestQueue, eventIDs)
}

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

	afterDeleted := timestamp(time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC))
	afterID := int64(math.MaxInt64)
	if raw := strings.TrimSpace(c.Query("cursor")); raw != "" {
		if len(raw) > 512 {
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidCursor)
		}
		cursor, err := decodeTrashCursor(raw)
		if err != nil {
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidCursor)
		}
		afterDeleted = timestamp(cursor.DeletedAt)
		afterID = cursor.ID
	}

	rows, err := e.nodes.ListTrash(c.Context(), nodes.ListTrashParams{
		OwnerID:      uid,
		AfterDeleted: afterDeleted,
		AfterID:      afterID,
		PageSize:     int32(limit + 1),
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListTrash)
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

	targets := make([]nodes.Node, 0, len(ids))
	for _, id := range ids {
		n, status, message := e.ownedNode(c.Context(), uid, id)
		if status != 0 {
			return api.Error(c, status, message)
		}
		if n.DeletedAt.Valid {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		locked, err := e.files.SubtreeHasActiveLock(c.Context(), id)
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToTrashNodes)
		}
		if locked {
			return api.Error(c, fiber.StatusConflict, ErrNodeLocked)
		}
		targets = append(targets, n)
	}

	retentionDays := defaultTrashRetentionDays
	if e.admin != nil {
		if settings, err := e.admin.GetSettings(c.Context()); err == nil && settings.Storage.TrashRetentionDays > 0 {
			retentionDays = settings.Storage.TrashRetentionDays
		}
	}
	now := time.Now().UTC()
	var eventIDs []int64
	var ingestEventIDs []int64
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		q := e.nodes.WithTx(tx)
		for _, n := range targets {
			if err := q.SoftDeleteSubtree(c.Context(), nodes.SoftDeleteSubtreeParams{
				DeletedAt:  timestamp(now),
				PurgeAfter: timestamp(now.Add(time.Duration(retentionDays) * 24 * time.Hour)),
				Path:       n.Path,
			}); err != nil {
				return err
			}
		}
		for _, n := range targets {
			events, err := q.UpsertSubtreeFileIndexEvents(c.Context(), n.Path)
			if err != nil {
				return err
			}
			eventIDs = append(eventIDs, events...)
			ingestEvents, err := q.UpsertSubtreeFileIngestEvents(c.Context(), n.Path)
			if err != nil {
				return err
			}
			ingestEventIDs = append(ingestEventIDs, ingestEvents...)
		}
		return nil
	})
	if err != nil {
		slog.Error("unable to trash nodes", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToTrashNodes)
	}

	e.enqueueSearchEvents(c.Context(), eventIDs)
	e.enqueueIngestEvents(c.Context(), ingestEventIDs)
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

	targets := make([]nodes.Node, 0, len(ids))
	for _, id := range ids {
		n, status, message := e.ownedNode(c.Context(), uid, id)
		if status != 0 {
			return api.Error(c, status, message)
		}
		if !n.DeletedAt.Valid {
			return api.Error(c, fiber.StatusBadRequest, ErrNotInTrash)
		}
		if n.ParentID != nil {
			parent, err := e.nodes.GetNode(c.Context(), *n.ParentID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return api.Error(c, fiber.StatusNotFound, ErrNotFound)
				}
				return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
			}
			if parent.DeletedAt.Valid {
				return api.Error(c, fiber.StatusConflict, ErrParentInTrash)
			}
		}
		targets = append(targets, n)
	}

	var eventIDs []int64
	var ingestEventIDs []int64
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		q := e.nodes.WithTx(tx)
		for _, n := range targets {
			if err := q.RestoreSubtree(c.Context(), nodes.RestoreSubtreeParams{
				Path:      n.Path,
				DeletedAt: n.DeletedAt,
			}); err != nil {
				return err
			}
			if err := q.MarkSubtreeFilesIndexPending(c.Context(), n.Path); err != nil {
				return err
			}
		}
		for _, n := range targets {
			events, err := q.UpsertSubtreeFileIndexEvents(c.Context(), n.Path)
			if err != nil {
				return err
			}
			eventIDs = append(eventIDs, events...)
			ingestEvents, err := q.UpsertSubtreeFileIngestEvents(c.Context(), n.Path)
			if err != nil {
				return err
			}
			ingestEventIDs = append(ingestEventIDs, ingestEvents...)
		}
		return nil
	})
	if err != nil {
		if isUniqueViolation(err) {
			return api.Error(c, fiber.StatusConflict, ErrNameAlreadyExists)
		}
		slog.Error("unable to restore nodes", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRestoreNodes)
	}

	e.enqueueSearchEvents(c.Context(), eventIDs)
	e.enqueueIngestEvents(c.Context(), ingestEventIDs)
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

	targets := make([]nodes.Node, 0, len(ids))
	for _, id := range ids {
		n, err := e.nodes.GetNode(c.Context(), id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
		}
		if n.OwnerID != uid {
			return api.Error(c, fiber.StatusForbidden, ErrWriteNotAllowed)
		}
		if n.Kind == nodes.NodeKindRoot {
			return api.Error(c, fiber.StatusBadRequest, ErrCannotTrashRoot)
		}
		if !n.DeletedAt.Valid {
			return api.Error(c, fiber.StatusBadRequest, ErrNotInTrash)
		}
		targets = append(targets, n)
	}
	if len(targets) == 0 {
		return c.SendStatus(fiber.StatusNoContent)
	}

	blobs := make(map[int64]nodes.ListSubtreePurgeBlobsRow)
	var eventIDs []int64
	var ingestEventIDs []int64
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		q := e.nodes.WithTx(tx)
		for _, n := range targets {
			events, err := q.UpsertSubtreeFileIndexEvents(c.Context(), n.Path)
			if err != nil {
				return err
			}
			eventIDs = append(eventIDs, events...)
			ingestEvents, err := q.UpsertSubtreeFileIngestEvents(c.Context(), n.Path)
			if err != nil {
				return err
			}
			ingestEventIDs = append(ingestEventIDs, ingestEvents...)

			rows, err := q.ListSubtreePurgeBlobs(c.Context(), n.Path)
			if err != nil {
				return err
			}
			for _, blob := range rows {
				blobs[blob.ID] = blob
			}
			if err := q.DeleteSubtreeFileVersions(c.Context(), n.Path); err != nil {
				return err
			}
			if err := q.DeleteUploadSessionsForSubtree(c.Context(), n.Path); err != nil {
				return err
			}
			if err := q.DeleteSubtreeNodes(c.Context(), n.Path); err != nil {
				return err
			}
		}

		if len(blobs) == 0 {
			return nil
		}
		blobIDs := make([]int64, 0, len(blobs))
		usage := make(map[int64]int64)
		for id, blob := range blobs {
			blobIDs = append(blobIDs, id)
			usage[blob.OwnerID] += blob.SizeBytes
		}
		if err := q.DeletePurgeBlobs(c.Context(), blobIDs); err != nil {
			return err
		}
		for ownerID, amount := range usage {
			if err := q.DecrementStorageUsage(c.Context(), nodes.DecrementStorageUsageParams{
				OwnerID: ownerID,
				Amount:  amount,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("unable to purge nodes", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToPurgeNodes)
	}

	for _, blob := range blobs {
		if blob.S3Key == "" {
			continue
		}
		if err := e.storage.Delete(c.Context(), blob.S3Key); err != nil {
			slog.Warn("unable to delete purged object", slog.String("key", blob.S3Key), slog.String("error", err.Error()))
		}
	}
	e.enqueueSearchEvents(c.Context(), eventIDs)
	e.enqueueIngestEvents(c.Context(), ingestEventIDs)
	return c.SendStatus(fiber.StatusNoContent)
}
