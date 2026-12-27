package drive

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/jackc/pgx/v5"
)

var errQuotaExceeded = errors.New("storage quota exceeded")

type PutConditions struct {
	RequireAbsent   bool
	RequireExisting bool
	ExpectedVersion *int64
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (s *Service) checkPutConditions(ctx context.Context, nq *nodes.Queries, parentID int64, name string, cond PutConditions) (*nodes.Node, error) {
	existing, err := nq.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: parentID, Name: name})
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, unexpected(err, "check destination")
		}
		if cond.RequireExisting || cond.ExpectedVersion != nil {
			return nil, httpError(http.StatusPreconditionFailed, "file does not exist")
		}
		return nil, nil
	}
	if existing.Kind != nodes.NodeKindFile {
		return nil, httpError(http.StatusMethodNotAllowed, "cannot overwrite a folder")
	}
	if cond.RequireAbsent {
		return nil, httpError(http.StatusPreconditionFailed, "file already exists")
	}
	if cond.ExpectedVersion != nil {
		if existing.CurrentVersionID == nil || *existing.CurrentVersionID != *cond.ExpectedVersion {
			return nil, httpError(http.StatusPreconditionFailed, "file version does not match")
		}
	}
	return &existing, nil
}

// BlobKey builds the storage object key for a file blob.
func BlobKey(ownerID, blobID int64) string {
	return "blobs/" + strconv.FormatInt(ownerID, 10) + "/" + strconv.FormatInt(blobID, 10)
}

func (s *Service) insertFileIndexEvent(ctx context.Context, f *files.Queries, id, nodeID, ownerID, versionID int64) error {
	payload, _ := json.Marshal(map[string]int64{
		"node_id": nodeID, "owner_id": ownerID, "version_id": versionID,
	})
	return f.InsertOutbox(ctx, files.InsertOutboxParams{
		ID: id, EventType: search.EventFileIndex, AggregateID: nodeID, Payload: payload,
	})
}

func (s *Service) insertFileIngestEvent(ctx context.Context, f *files.Queries, id, nodeID, ownerID, versionID, profileID int64) error {
	payload, _ := json.Marshal(map[string]int64{
		"node_id": nodeID, "owner_id": ownerID, "version_id": versionID, "profile_id": profileID,
	})
	return f.InsertOutbox(ctx, files.InsertOutboxParams{
		ID: id, EventType: ingest.EventFileIngest, AggregateID: nodeID, Payload: payload,
	})
}

func (s *Service) enqueue(ctx context.Context, q interface {
	Enqueue(ctx context.Context, value string) error
}, eventID int64) {
	if q == nil || eventID == 0 {
		return
	}
	if err := q.Enqueue(ctx, strconv.FormatInt(eventID, 10)); err != nil {
		slog.Warn("unable to enqueue event", slog.Int64("event_id", eventID), slog.String("error", err.Error()))
	}
}

func (s *Service) enqueueAll(ctx context.Context, q interface {
	Enqueue(ctx context.Context, value string) error
}, ids []int64) {
	if q == nil {
		return
	}
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		s.enqueue(ctx, q, id)
	}
}

// Mkdir creates an empty folder.
func (s *Service) Mkdir(ctx context.Context, userID int64, parentID int64, name string) (nodes.Node, error) {
	if err := ValidateName(name); err != nil {
		return nodes.Node{}, err
	}
	var result nodes.Node
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		nq := s.nodes.WithTx(tx)
		parent, err := nq.GetNodeForUpdate(ctx, parentID)
		if err != nil || parent.DeletedAt.Valid || parent.OwnerID != userID {
			if err == nil || errors.Is(err, pgx.ErrNoRows) {
				return httpError(http.StatusNotFound, "parent folder not found")
			}
			return err
		}
		if parent.Kind == nodes.NodeKindFile {
			return httpError(http.StatusConflict, "parent is not a folder")
		}
		active, err := nodelocks.ListEffective(ctx, tx, parentID)
		if err != nil {
			return err
		}
		for _, l := range active {
			if l.Source == nodelocks.SourceWOPI {
				return httpError(http.StatusLocked, "folder is locked")
			}
		}
		existing, err := nq.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: parentID, Name: name})
		if err == nil && !existing.DeletedAt.Valid {
			return httpError(http.StatusMethodNotAllowed, "a file or folder with this name already exists")
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		taken, err := caseInsensitiveSiblingExists(ctx, tx, parentID, name, 0)
		if err != nil {
			return err
		}
		if taken {
			return httpError(http.StatusMethodNotAllowed, "a file or folder with this name already exists")
		}
		created, err := nq.CreateFolder(ctx, nodes.CreateFolderParams{
			ID: s.id.Generate().Int64(), ParentID: parentID, Name: name,
		})
		if err != nil {
			if pgconv.IsUniqueViolation(err) {
				return httpError(http.StatusMethodNotAllowed, "a file or folder with this name already exists")
			}
			return err
		}
		if err := nq.BumpNodeModified(ctx, parentID); err != nil {
			return err
		}
		result = created
		return nil
	})
	if err != nil {
		var de *Error
		if errors.As(err, &de) {
			return nodes.Node{}, de
		}
		return nodes.Node{}, unexpected(err, "create folder")
	}
	return result, nil
}

// Delete moves a file or folder subtree to Trash.
func (s *Service) Delete(ctx context.Context, userID int64, node nodes.Node) error {
	if node.Kind == nodes.NodeKindRoot {
		return httpError(http.StatusForbidden, "the root cannot be deleted")
	}
	if node.OwnerID != userID {
		return httpError(http.StatusNotFound, "not found")
	}
	var searchEventIDs, ingestEventIDs []int64
	var parentID *int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		nq := s.nodes.WithTx(tx)
		locked, err := nq.GetNodeForUpdate(ctx, node.ID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpError(http.StatusNotFound, "not found")
			}
			return err
		}
		if locked.DeletedAt.Valid || locked.Kind == nodes.NodeKindRoot {
			return httpError(http.StatusNotFound, "not found")
		}
		locks, err := nodelocks.ListForSubtree(ctx, tx, node.ID)
		if err != nil {
			return err
		}
		for _, l := range locks {
			if l.Source == nodelocks.SourceWOPI {
				return httpError(http.StatusLocked, "file or folder is locked by the office editor")
			}
		}
		now := time.Now().UTC()
		if err := nq.SoftDeleteSubtree(ctx, nodes.SoftDeleteSubtreeParams{
			DeletedAt:  pgconv.Timestamptz(now),
			PurgeAfter: pgconv.Timestamptz(now.Add(time.Duration(s.retentionDays(ctx)) * 24 * time.Hour)),
			Path:       locked.Path,
		}); err != nil {
			return err
		}
		searchEvents, err := nq.UpsertSubtreeFileIndexEvents(ctx, locked.Path)
		if err != nil {
			return err
		}
		ingestEvents, err := nq.UpsertSubtreeFileIngestEvents(ctx, locked.Path)
		if err != nil {
			return err
		}
		searchEventIDs = searchEvents
		ingestEventIDs = ingestEvents
		parentID = locked.ParentID
		if parentID != nil {
			if err := nq.BumpNodeModified(ctx, *parentID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		var de *Error
		if errors.As(err, &de) {
			return de
		}
		return unexpected(err, "delete file")
	}
	s.enqueueAll(ctx, s.queue, searchEventIDs)
	s.enqueueAll(ctx, s.ingestQueue, ingestEventIDs)
	return nil
}

// ListChildren returns every direct child of a folder.
func (s *Service) ListChildren(ctx context.Context, parentID int64) ([]nodes.Node, error) {
	children, err := s.nodes.ListAllChildren(ctx, parentID)
	if err != nil {
		return nil, unexpected(err, "list folder")
	}
	return children, nil
}
