package drive

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/jackc/pgx/v5"
)

// Move renames and/or reparents a node subtree. It returns whether the
// destination was newly created (false when an existing destination was
// overwritten).
func (s *Service) Move(ctx context.Context, userID int64, src nodes.Node, destParent nodes.Node, destName string, noOverwrite bool) (bool, error) {
	if src.Kind == nodes.NodeKindRoot {
		return false, httpError(http.StatusForbidden, "the root cannot be moved")
	}
	if err := ValidateName(destName); err != nil {
		return false, err
	}
	var created bool
	var searchEventIDs, ingestEventIDs []int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		nq := s.nodes.WithTx(tx)
		if _, err := nq.GetNodeForUpdate(ctx, destParent.ID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpError(http.StatusConflict, "destination folder not found")
			}
			return err
		}
		lockedSrc, err := nq.GetNodeForUpdate(ctx, src.ID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpError(http.StatusNotFound, "not found")
			}
			return err
		}
		if lockedSrc.DeletedAt.Valid || lockedSrc.OwnerID != userID || lockedSrc.Kind == nodes.NodeKindRoot {
			return httpError(http.StatusNotFound, "not found")
		}
		parent, err := nq.GetNode(ctx, destParent.ID)
		if err != nil || parent.DeletedAt.Valid || parent.OwnerID != userID {
			if err == nil || errors.Is(err, pgx.ErrNoRows) {
				return httpError(http.StatusConflict, "destination folder not found")
			}
			return err
		}
		if parent.Kind == nodes.NodeKindFile {
			return httpError(http.StatusConflict, "destination parent is not a folder")
		}
		if parent.Path == lockedSrc.Path || strings.HasPrefix(parent.Path, lockedSrc.Path+".") {
			return httpError(http.StatusConflict, "cannot move a folder into itself")
		}
		if err := s.rejectWopiLocks(ctx, tx, lockedSrc.ID, true); err != nil {
			return err
		}
		existing, err := nq.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: parent.ID, Name: destName})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			if existing.ID == lockedSrc.ID {
				return httpError(http.StatusForbidden, "source and destination are the same")
			}
			if existing.Path == lockedSrc.Path || strings.HasPrefix(lockedSrc.Path, existing.Path+".") {
				return httpError(http.StatusConflict, "cannot overwrite an ancestor of the source")
			}
			if noOverwrite {
				return httpError(http.StatusPreconditionFailed, "destination already exists")
			}
			if err := s.rejectWopiLocks(ctx, tx, existing.ID, true); err != nil {
				return err
			}
			se, ie, err := s.softDeleteSubtree(ctx, nq, existing.Path)
			if err != nil {
				return err
			}
			searchEventIDs = append(searchEventIDs, se...)
			ingestEventIDs = append(ingestEventIDs, ie...)
		}
		taken, err := caseInsensitiveSiblingExists(ctx, tx, parent.ID, destName, lockedSrc.ID)
		if err != nil {
			return err
		}
		if taken {
			return httpError(http.StatusConflict, "a file or folder with this name already exists")
		}
		if lockedSrc.ParentID == nil {
			return httpError(http.StatusForbidden, "the root cannot be moved")
		}
		oldParent, err := nq.GetNode(ctx, *lockedSrc.ParentID)
		if err != nil {
			return err
		}
		if err := nq.SetParent(ctx, nodes.SetParentParams{ID: lockedSrc.ID, ParentID: parent.ID, Name: &destName}); err != nil {
			if pgconv.IsUniqueViolation(err) {
				return httpError(http.StatusConflict, "a file or folder with this name already exists")
			}
			return err
		}
		if err := nq.MoveSubtree(ctx, nodes.MoveSubtreeParams{
			NewParentPath: parent.Path,
			OldParentPath: oldParent.Path,
			OldPath:       lockedSrc.Path,
		}); err != nil {
			return err
		}
		if err := nq.BumpNodeModified(ctx, oldParent.ID); err != nil {
			return err
		}
		if oldParent.ID != parent.ID {
			if err := nq.BumpNodeModified(ctx, parent.ID); err != nil {
				return err
			}
		}
		newPath := parent.Path + "." + strconv.FormatInt(lockedSrc.ID, 10)
		events, err := nq.UpsertSubtreeFileIndexEvents(ctx, newPath)
		if err != nil {
			return err
		}
		searchEventIDs = append(searchEventIDs, events...)
		created = err == nil && existing.ID == 0
		return nil
	})
	if err != nil {
		var de *Error
		if errors.As(err, &de) {
			return false, de
		}
		return false, unexpected(err, "move file")
	}
	s.enqueueAll(ctx, s.queue, searchEventIDs)
	s.enqueueAll(ctx, s.ingestQueue, ingestEventIDs)
	return created, nil
}

func (s *Service) rejectWopiLocks(ctx context.Context, q nodelocks.Querier, nodeID int64, subtree bool) error {
	blocked, err := s.hasForeignLock(ctx, q, nodeID, subtree)
	if err != nil {
		return err
	}
	if blocked {
		return httpError(http.StatusLocked, "file or folder is locked by the office editor")
	}
	return nil
}

func (s *Service) softDeleteSubtree(ctx context.Context, nq *nodes.Queries, path string) ([]int64, []int64, error) {
	now := time.Now().UTC()
	if err := nq.SoftDeleteSubtree(ctx, nodes.SoftDeleteSubtreeParams{
		DeletedAt:  pgconv.Timestamptz(now),
		PurgeAfter: pgconv.Timestamptz(now.Add(time.Duration(s.retentionDays(ctx)) * 24 * time.Hour)),
		Path:       path,
	}); err != nil {
		return nil, nil, err
	}
	searchEvents, err := nq.UpsertSubtreeFileIndexEvents(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	ingestEvents, err := nq.UpsertSubtreeFileIngestEvents(ctx, path)
	if err != nil {
		return nil, nil, err
	}
	return searchEvents, ingestEvents, nil
}
