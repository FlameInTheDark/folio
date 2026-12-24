package maintenance

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/FlameInTheDark/folio/internal/queue"
	"github.com/FlameInTheDark/folio/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Worker struct {
	pool        *pgxpool.Pool
	nodes       *nodes.Queries
	adminQ      *admindb.Queries
	admin       *adminservice.Service
	storage     storage.Storage
	searchQueue queue.Queue
	ingestQueue queue.Queue
	notifier    *notifications.Service
	interval    time.Duration
}

func New(pool *pgxpool.Pool, adminService *adminservice.Service, store storage.Storage, searchQueue, ingestQueue queue.Queue) *Worker {
	return &Worker{
		pool:        pool,
		nodes:       nodes.New(pool),
		adminQ:      admindb.New(pool),
		admin:       adminService,
		storage:     store,
		searchQueue: searchQueue,
		ingestQueue: ingestQueue,
		interval:    5 * time.Minute,
	}
}

func (w *Worker) SetNotifications(service *notifications.Service) {
	w.notifier = service
}

func (w *Worker) Run(ctx context.Context) {
	slog.Info("maintenance worker started")
	defer slog.Info("maintenance worker stopped")
	w.runOnce(ctx)
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.runOnce(ctx)
		}
	}
}

func (w *Worker) runOnce(ctx context.Context) {
	if err := w.purgeExpiredTrash(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("trash purge maintenance failed", slog.String("error", err.Error()))
	}
	if err := w.cleanupAuditLog(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("audit log cleanup failed", slog.String("error", err.Error()))
	}
	if err := w.cleanupNotifications(ctx); err != nil && ctx.Err() == nil {
		slog.Warn("notification cleanup failed", slog.String("error", err.Error()))
	}
}

func (w *Worker) purgeExpiredTrash(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ids, err := w.nodes.ListExpiredNodeIDs(ctx, 50)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		processed := 0
		for _, id := range ids {
			n, err := w.nodes.GetNode(ctx, id)
			if err != nil || !n.DeletedAt.Valid {
				continue
			}
			if err := w.purgeNode(ctx, n); err != nil {
				slog.Warn("unable to purge expired trash item", slog.Int64("node_id", id), slog.String("error", err.Error()))
				continue
			}
			processed++
		}
		if processed == 0 {
			return nil
		}
	}
}

func (w *Worker) purgeNode(ctx context.Context, n nodes.Node) error {
	blobs := make(map[int64]nodes.ListSubtreePurgeBlobsRow)
	var indexEvents, ingestEvents []int64
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		q := w.nodes.WithTx(tx)
		idx, err := q.UpsertSubtreeFileIndexEvents(ctx, n.Path)
		if err != nil {
			return err
		}
		indexEvents = idx
		ing, err := q.UpsertSubtreeFileIngestEvents(ctx, n.Path)
		if err != nil {
			return err
		}
		ingestEvents = ing
		rows, err := q.ListSubtreePurgeBlobs(ctx, n.Path)
		if err != nil {
			return err
		}
		for _, blob := range rows {
			blobs[blob.ID] = blob
		}
		if err := q.DeleteSubtreeFileVersions(ctx, n.Path); err != nil {
			return err
		}
		if err := q.DeleteUploadSessionsForSubtree(ctx, n.Path); err != nil {
			return err
		}
		if err := q.DeleteSubtreeNodes(ctx, n.Path); err != nil {
			return err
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
		if err := q.DeletePurgeBlobs(ctx, blobIDs); err != nil {
			return err
		}
		for ownerID, amount := range usage {
			if err := q.DecrementStorageUsage(ctx, nodes.DecrementStorageUsageParams{OwnerID: ownerID, Amount: amount}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, blob := range blobs {
		if blob.S3Key == "" || w.storage == nil {
			continue
		}
		if err := w.storage.Delete(ctx, blob.S3Key); err != nil {
			slog.Warn("unable to delete expired trash object", slog.String("key", blob.S3Key), slog.String("error", err.Error()))
		}
	}
	w.enqueue(ctx, w.searchQueue, indexEvents)
	w.enqueue(ctx, w.ingestQueue, ingestEvents)
	return nil
}

func (w *Worker) enqueue(ctx context.Context, q queue.Queue, ids []int64) {
	if q == nil {
		return
	}
	for _, id := range ids {
		if err := q.Enqueue(ctx, strconv.FormatInt(id, 10)); err != nil {
			slog.Warn("unable to enqueue maintenance event", slog.Int64("event_id", id), slog.String("error", err.Error()))
		}
	}
}

func (w *Worker) cleanupAuditLog(ctx context.Context) error {
	settings, err := w.admin.GetSettings(ctx)
	if err != nil {
		return err
	}
	days := settings.Security.ActivityRetentionDays
	if days <= 0 {
		days = adminservice.DefaultActivityDays
	}
	before := time.Now().UTC().AddDate(0, 0, -days)
	_, err = w.adminQ.DeleteAuditLogBefore(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	return err
}

func (w *Worker) cleanupNotifications(ctx context.Context) error {
	if w.notifier == nil {
		return nil
	}
	settings, err := w.admin.GetSettings(ctx)
	if err != nil {
		return err
	}
	days := settings.Security.NotificationRetentionDays
	if days <= 0 {
		days = adminservice.DefaultNotificationDays
	}
	before := time.Now().UTC().AddDate(0, 0, -days)
	_, err = w.notifier.PruneBefore(ctx, before)
	return err
}
