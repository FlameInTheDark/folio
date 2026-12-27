package nodes

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/gofiber/fiber/v3"
)

type TrashCursor struct {
	DeletedAt time.Time `json:"d"`
	ID        int64     `json:"i"`
}

func (c TrashCursor) Encode() string {
	return api.EncodeCursor(c)
}

func decodeTrashCursor(raw string) (*TrashCursor, error) {
	var c TrashCursor
	if err := api.DecodeCursor(raw, &c); err != nil {
		return nil, err
	}
	if c.ID < 0 || c.DeletedAt.IsZero() {
		return nil, errors.New("invalid trash cursor")
	}
	return &c, nil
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
