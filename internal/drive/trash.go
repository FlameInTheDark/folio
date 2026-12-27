package drive

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/jackc/pgx/v5"
)

const defaultTrashRetentionDays = 30

func (s *Service) ListTrash(ctx context.Context, params nodes.ListTrashParams) ([]nodes.ListTrashRow, error) {
	rows, err := s.nodes.ListTrash(ctx, params)
	if err != nil {
		return nil, httpError(http.StatusInternalServerError, "unable to list trash")
	}
	return rows, nil
}

func (s *Service) ownedTrashNode(ctx context.Context, userID, id int64) (nodes.Node, error) {
	n, err := s.nodes.GetNode(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, httpError(http.StatusNotFound, "not found")
		}
		return nodes.Node{}, httpError(http.StatusInternalServerError, "unable to get node")
	}
	if n.OwnerID != userID {
		return nodes.Node{}, httpError(http.StatusForbidden, "write not allowed")
	}
	if n.Kind == nodes.NodeKindRoot {
		return nodes.Node{}, httpError(http.StatusBadRequest, "cannot move root to trash")
	}
	return n, nil
}

func (s *Service) TrashNodes(ctx context.Context, userID int64, ids []int64) error {
	targets := make([]nodes.Node, 0, len(ids))
	for _, id := range ids {
		n, err := s.ownedTrashNode(ctx, userID, id)
		if err != nil {
			return err
		}
		if n.DeletedAt.Valid {
			return httpError(http.StatusBadRequest, "bad request")
		}
		locked, err := s.files.SubtreeHasActiveLock(ctx, id)
		if err != nil {
			return httpError(http.StatusInternalServerError, "unable to move nodes to trash")
		}
		if locked {
			return httpError(http.StatusConflict, "file is locked for editing")
		}
		targets = append(targets, n)
	}

	retentionDays := defaultTrashRetentionDays
	if s.admin != nil {
		if settings, err := s.admin.GetSettings(ctx); err == nil && settings.Storage.TrashRetentionDays > 0 {
			retentionDays = settings.Storage.TrashRetentionDays
		}
	}
	now := time.Now().UTC()
	var eventIDs []int64
	var ingestEventIDs []int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.nodes.WithTx(tx)
		for _, n := range targets {
			if err := q.SoftDeleteSubtree(ctx, nodes.SoftDeleteSubtreeParams{
				DeletedAt:  pgconv.Timestamptz(now),
				PurgeAfter: pgconv.Timestamptz(now.Add(time.Duration(retentionDays) * 24 * time.Hour)),
				Path:       n.Path,
			}); err != nil {
				return err
			}
		}
		for _, n := range targets {
			events, err := q.UpsertSubtreeFileIndexEvents(ctx, n.Path)
			if err != nil {
				return err
			}
			eventIDs = append(eventIDs, events...)
			ingestEvents, err := q.UpsertSubtreeFileIngestEvents(ctx, n.Path)
			if err != nil {
				return err
			}
			ingestEventIDs = append(ingestEventIDs, ingestEvents...)
		}
		return nil
	})
	if err != nil {
		slog.Error("unable to trash nodes", slog.String("error", err.Error()))
		return httpError(http.StatusInternalServerError, "unable to move nodes to trash")
	}
	s.enqueueAll(ctx, s.queue, eventIDs)
	s.enqueueAll(ctx, s.ingestQueue, ingestEventIDs)
	return nil
}

func (s *Service) RestoreNodes(ctx context.Context, userID int64, ids []int64) error {
	targets := make([]nodes.Node, 0, len(ids))
	for _, id := range ids {
		n, err := s.ownedTrashNode(ctx, userID, id)
		if err != nil {
			return err
		}
		if !n.DeletedAt.Valid {
			return httpError(http.StatusBadRequest, "node is not in trash")
		}
		if n.ParentID != nil {
			parent, err := s.nodes.GetNode(ctx, *n.ParentID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return httpError(http.StatusNotFound, "not found")
				}
				return httpError(http.StatusInternalServerError, "unable to get parent node")
			}
			if parent.DeletedAt.Valid {
				return httpError(http.StatusConflict, "parent folder is in trash")
			}
		}
		targets = append(targets, n)
	}

	var eventIDs []int64
	var ingestEventIDs []int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.nodes.WithTx(tx)
		for _, n := range targets {
			if err := q.RestoreSubtree(ctx, nodes.RestoreSubtreeParams{
				Path:      n.Path,
				DeletedAt: n.DeletedAt,
			}); err != nil {
				return err
			}
			if err := q.MarkSubtreeFilesIndexPending(ctx, n.Path); err != nil {
				return err
			}
		}
		for _, n := range targets {
			events, err := q.UpsertSubtreeFileIndexEvents(ctx, n.Path)
			if err != nil {
				return err
			}
			eventIDs = append(eventIDs, events...)
			ingestEvents, err := q.UpsertSubtreeFileIngestEvents(ctx, n.Path)
			if err != nil {
				return err
			}
			ingestEventIDs = append(ingestEventIDs, ingestEvents...)
		}
		return nil
	})
	if err != nil {
		if pgconv.IsUniqueViolation(err) {
			return httpError(http.StatusConflict, "name already exists")
		}
		slog.Error("unable to restore nodes", slog.String("error", err.Error()))
		return httpError(http.StatusInternalServerError, "unable to restore nodes")
	}
	s.enqueueAll(ctx, s.queue, eventIDs)
	s.enqueueAll(ctx, s.ingestQueue, ingestEventIDs)
	return nil
}

func (s *Service) PurgeNodes(ctx context.Context, userID int64, ids []int64) error {
	targets := make([]nodes.Node, 0, len(ids))
	for _, id := range ids {
		n, err := s.nodes.GetNode(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return httpError(http.StatusInternalServerError, "unable to get node")
		}
		if n.OwnerID != userID {
			return httpError(http.StatusForbidden, "write not allowed")
		}
		if n.Kind == nodes.NodeKindRoot {
			return httpError(http.StatusBadRequest, "cannot move root to trash")
		}
		if !n.DeletedAt.Valid {
			return httpError(http.StatusBadRequest, "node is not in trash")
		}
		targets = append(targets, n)
	}
	if len(targets) == 0 {
		return nil
	}

	blobs := make(map[int64]nodes.ListSubtreePurgeBlobsRow)
	var eventIDs []int64
	var ingestEventIDs []int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.nodes.WithTx(tx)
		for _, n := range targets {
			events, err := q.UpsertSubtreeFileIndexEvents(ctx, n.Path)
			if err != nil {
				return err
			}
			eventIDs = append(eventIDs, events...)
			ingestEvents, err := q.UpsertSubtreeFileIngestEvents(ctx, n.Path)
			if err != nil {
				return err
			}
			ingestEventIDs = append(ingestEventIDs, ingestEvents...)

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
			if err := q.DecrementStorageUsage(ctx, nodes.DecrementStorageUsageParams{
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
		return httpError(http.StatusInternalServerError, "unable to permanently delete nodes")
	}

	for _, blob := range blobs {
		if blob.S3Key == "" {
			continue
		}
		if err := s.storage.Delete(ctx, blob.S3Key); err != nil {
			slog.Warn("unable to delete purged object", slog.String("key", blob.S3Key), slog.String("error", err.Error()))
		}
	}
	s.enqueueAll(ctx, s.queue, eventIDs)
	s.enqueueAll(ctx, s.ingestQueue, ingestEventIDs)
	return nil
}
