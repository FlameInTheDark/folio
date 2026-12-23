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
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var errQuotaExceeded = errors.New("storage quota exceeded")

func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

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

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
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

// PutFile creates or overwrites a file from a stream.
func (s *Service) PutFile(ctx context.Context, userID int64, parentID int64, name string, body io.Reader, contentLength int64, contentType string, cond PutConditions) (nodes.Node, bool, error) {
	if err := ValidateName(name); err != nil {
		return nodes.Node{}, false, err
	}
	parent, err := s.nodes.GetNode(ctx, parentID)
	if err != nil || parent.DeletedAt.Valid || parent.OwnerID != userID {
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, false, httpError(http.StatusNotFound, "parent folder not found")
		}
		return nodes.Node{}, false, unexpected(err, "load parent")
	}
	if parent.Kind == nodes.NodeKindFile {
		return nodes.Node{}, false, httpError(http.StatusConflict, "parent is not a folder")
	}
	existing, err := s.checkPutConditions(ctx, s.nodes, parentID, name, cond)
	if err != nil {
		return nodes.Node{}, false, err
	}
	if existing == nil {
		taken, err := caseInsensitiveSiblingExists(ctx, s.pool, parentID, name, 0)
		if err != nil {
			return nodes.Node{}, false, unexpected(err, "check name")
		}
		if taken {
			return nodes.Node{}, false, httpError(http.StatusConflict, "a file or folder with this name already exists")
		}
	}

	pol, err := s.policyFor(ctx, s.files, parentID)
	if err != nil {
		return nodes.Node{}, false, unexpected(err, "load folder policy")
	}
	mimeType := normalizeMime(contentType, name)
	if err := pol.checkMime(mimeType); err != nil {
		return nodes.Node{}, false, err
	}
	aiEnabled, autoIndex, _, versioning, maxUpload := s.aiSettings(ctx)
	limit := maxUpload
	if limit <= 0 {
		limit = 500_000_000
	}
	if pol.MaxFileSize > 0 && pol.MaxFileSize < limit {
		limit = pol.MaxFileSize
	}
	if contentLength >= 0 {
		if contentLength > limit {
			return nodes.Node{}, false, httpError(http.StatusRequestEntityTooLarge, "file is too large")
		}
		if err := pol.checkSize(contentLength); err != nil {
			return nodes.Node{}, false, err
		}
	}

	blobID := s.id.Generate().Int64()
	key := blobKey(parent.OwnerID, blobID)
	counter := &countingReader{r: io.LimitReader(body, limit+1)}
	if err := s.storage.Put(ctx, key, counter); err != nil {
		_ = s.storage.Delete(context.Background(), key)
		return nodes.Node{}, false, unexpected(err, "store file")
	}
	if counter.n > limit {
		_ = s.storage.Delete(context.Background(), key)
		return nodes.Node{}, false, httpError(http.StatusRequestEntityTooLarge, "file is too large")
	}
	if err := pol.checkSize(counter.n); err != nil {
		_ = s.storage.Delete(context.Background(), key)
		return nodes.Node{}, false, err
	}

	size := counter.n
	var result nodes.Node
	created := false
	var searchEventID, ingestEventID int64
	var oldKeys []string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		nq := s.nodes.WithTx(tx)
		fq := s.files.WithTx(tx)
		lockedParent, err := nq.GetNodeForUpdate(ctx, parentID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpError(http.StatusNotFound, "parent folder not found")
			}
			return err
		}
		if lockedParent.DeletedAt.Valid || lockedParent.Kind == nodes.NodeKindFile || lockedParent.OwnerID != userID {
			return httpError(http.StatusNotFound, "parent folder not found")
		}
		existing, err := s.checkPutConditions(ctx, nq, parentID, name, cond)
		if err != nil {
			return err
		}
		if existing == nil {
			taken, err := caseInsensitiveSiblingExists(ctx, tx, parentID, name, 0)
			if err != nil {
				return err
			}
			if taken {
				return httpError(http.StatusConflict, "a file or folder with this name already exists")
			}
		}
		pol, err := s.policyFor(ctx, fq, parentID)
		if err != nil {
			return err
		}
		isUpdate := existing != nil
		if isUpdate {
			activeLock, active, err := nodelocks.Effective(ctx, tx, existing.ID, true)
			if err != nil {
				return err
			}
			if active && activeLock.Source == nodelocks.SourceWOPI {
				return httpError(http.StatusLocked, "file is locked by the office editor")
			}
		}
		var shouldIndex bool
		if isUpdate {
			shouldIndex = s.shouldReingest(ctx, fq, lockedParent.OwnerID, pol)
		} else {
			shouldIndex = s.shouldIndexNew(pol, aiEnabled, autoIndex)
		}
		status := files.IndexStatusSkipped
		profile := int64(0)
		if shouldIndex {
			status = files.IndexStatusPending
			profile, err = s.resolveIngestProfile(ctx, fq, lockedParent.OwnerID, pol)
			if err != nil {
				return err
			}
		}
		var profileID *int64
		if profile > 0 {
			profileID = &profile
		}
		if _, err := fq.CreateBlob(ctx, files.CreateBlobParams{
			ID: blobID, OwnerID: lockedParent.OwnerID, S3Key: key, SizeBytes: size, MimeType: mimeType,
		}); err != nil {
			return err
		}
		if err := fq.EnsureStorageUsage(ctx, lockedParent.OwnerID); err != nil {
			return err
		}

		if !isUpdate {
			nodeID := s.id.Generate().Int64()
			versionID := s.id.Generate().Int64()
			node, err := nq.CreateFileNode(ctx, nodes.CreateFileNodeParams{
				ID: nodeID, ParentID: parentID, Name: name, VersionID: versionID, SizeBytes: size, MimeType: mimeType,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return httpError(http.StatusConflict, "parent folder not found")
				}
				if isUniqueViolation(err) {
					return httpError(http.StatusConflict, "a file or folder with this name already exists")
				}
				return err
			}
			if _, err := fq.CreateFileVersion(ctx, files.CreateFileVersionParams{
				ID: versionID, NodeID: node.ID, BlobID: blobID, IngestProfileID: profileID,
				VersionNo: 1, IndexStatus: status, CreatedBy: userID,
			}); err != nil {
				return err
			}
			adjusted, err := fq.AdjustStorageUsage(ctx, files.AdjustStorageUsageParams{OwnerID: lockedParent.OwnerID, Delta: size})
			if err != nil {
				return err
			}
			if adjusted == 0 {
				return errQuotaExceeded
			}
			searchEventID = s.id.Generate().Int64()
			if err := s.insertFileIndexEvent(ctx, fq, searchEventID, node.ID, lockedParent.OwnerID, versionID); err != nil {
				return err
			}
			if status == files.IndexStatusPending {
				ingestEventID = s.id.Generate().Int64()
				if err := s.insertFileIngestEvent(ctx, fq, ingestEventID, node.ID, lockedParent.OwnerID, versionID, profile); err != nil {
					return err
				}
			}
			if err := nq.BumpNodeModified(ctx, parentID); err != nil {
				return err
			}
			result, err = nq.GetNode(ctx, node.ID)
			if err != nil {
				return err
			}
			created = true
			return nil
		}

		// Update the existing file as a new version.
		if _, err := nq.GetNodeForUpdate(ctx, existing.ID); err != nil {
			return err
		}
		nextVersion, err := fq.NextVersionNo(ctx, existing.ID)
		if err != nil {
			return err
		}
		if err := fq.CarryNodeIndexedAt(ctx, existing.ID); err != nil {
			return err
		}
		versionID := s.id.Generate().Int64()
		versionRow, err := fq.CreateFileVersion(ctx, files.CreateFileVersionParams{
			ID: versionID, NodeID: existing.ID, BlobID: blobID, IngestProfileID: profileID,
			VersionNo: nextVersion, IndexStatus: status, CreatedBy: userID,
		})
		if err != nil {
			return err
		}
		_ = versionRow
		if err := nq.SetCurrentVersion(ctx, nodes.SetCurrentVersionParams{NodeID: existing.ID, VersionID: versionID}); err != nil {
			return err
		}
		adjusted, err := fq.AdjustStorageUsage(ctx, files.AdjustStorageUsageParams{OwnerID: lockedParent.OwnerID, Delta: size})
		if err != nil {
			return err
		}
		if adjusted == 0 {
			return errQuotaExceeded
		}
		if !versioning {
			oldBlobs, err := fq.DeleteOldFileVersions(ctx, files.DeleteOldFileVersionsParams{NodeID: existing.ID, KeepVersionID: versionID})
			if err != nil {
				return err
			}
			if len(oldBlobs) > 0 {
				ids := make([]int64, 0, len(oldBlobs))
				var oldSize int64
				for _, old := range oldBlobs {
					ids = append(ids, old.ID)
					oldSize += old.SizeBytes
					oldKeys = append(oldKeys, old.S3Key)
				}
				if err := fq.DeleteBlobsByIDs(ctx, ids); err != nil {
					return err
				}
				if err := fq.DecrementStorageUsageByOwner(ctx, files.DecrementStorageUsageByOwnerParams{OwnerID: lockedParent.OwnerID, Amount: oldSize}); err != nil {
					return err
				}
			}
		}
		searchEventID = s.id.Generate().Int64()
		if err := s.insertFileIndexEvent(ctx, fq, searchEventID, existing.ID, lockedParent.OwnerID, versionID); err != nil {
			return err
		}
		if status == files.IndexStatusPending {
			ingestEventID = s.id.Generate().Int64()
			if err := s.insertFileIngestEvent(ctx, fq, ingestEventID, existing.ID, lockedParent.OwnerID, versionID, profile); err != nil {
				return err
			}
		}
		if err := nq.BumpNodeModified(ctx, parentID); err != nil {
			return err
		}
		result, err = nq.GetNode(ctx, existing.ID)
		return err
	})
	if err != nil {
		_ = s.storage.Delete(context.Background(), key)
		switch {
		case errors.Is(err, errQuotaExceeded):
			return nodes.Node{}, false, httpError(http.StatusInsufficientStorage, "storage quota exceeded")
		default:
			var de *Error
			if errors.As(err, &de) {
				return nodes.Node{}, false, de
			}
			return nodes.Node{}, false, unexpected(err, "save file")
		}
	}
	for _, oldKey := range oldKeys {
		_ = s.storage.Delete(context.Background(), oldKey)
	}
	s.enqueue(ctx, s.queue, searchEventID)
	s.enqueue(ctx, s.ingestQueue, ingestEventID)
	return result, created, nil
}

func blobKey(ownerID, blobID int64) string {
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
		if err == nil && existing.DeletedAt.Valid == false {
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
			if isUniqueViolation(err) {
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
			DeletedAt:  ts(now),
			PurgeAfter: ts(now.Add(time.Duration(s.retentionDays(ctx)) * 24 * time.Hour)),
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
