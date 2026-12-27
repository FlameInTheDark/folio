package drive

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/metadata"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/jackc/pgx/v5"
)

type putFileInput struct {
	userID     int64
	parentID   int64
	name       string
	mimeType   string
	key        string
	blobID     int64
	size       int64
	cond       PutConditions
	aiEnabled  bool
	autoIndex  bool
	versioning bool
}

type putFileResult struct {
	node            nodes.Node
	created         bool
	searchEventID   int64
	ingestEventID   int64
	metadataEventID int64
	oldKeys         []string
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
	mimeType := NormalizeMime(contentType, name)
	if err := pol.CheckMime(mimeType); err != nil {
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
		if err := pol.CheckSize(contentLength); err != nil {
			return nodes.Node{}, false, err
		}
	}

	blobID := s.id.Generate().Int64()
	key := BlobKey(parent.OwnerID, blobID)
	counter := &countingReader{r: io.LimitReader(body, limit+1)}
	if err := s.storage.Put(ctx, key, counter); err != nil {
		_ = s.storage.Delete(context.Background(), key)
		return nodes.Node{}, false, unexpected(err, "store file")
	}
	if counter.n > limit {
		_ = s.storage.Delete(context.Background(), key)
		return nodes.Node{}, false, httpError(http.StatusRequestEntityTooLarge, "file is too large")
	}
	if err := pol.CheckSize(counter.n); err != nil {
		_ = s.storage.Delete(context.Background(), key)
		return nodes.Node{}, false, err
	}

	result, err := s.commitPutFile(ctx, putFileInput{
		userID:     userID,
		parentID:   parentID,
		name:       name,
		mimeType:   mimeType,
		key:        key,
		blobID:     blobID,
		size:       counter.n,
		cond:       cond,
		aiEnabled:  aiEnabled,
		autoIndex:  autoIndex,
		versioning: versioning,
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
	for _, oldKey := range result.oldKeys {
		_ = s.storage.Delete(context.Background(), oldKey)
	}
	s.enqueue(ctx, s.queue, result.searchEventID)
	s.enqueue(ctx, s.ingestQueue, result.ingestEventID)
	s.enqueue(ctx, s.metadataQueue, result.metadataEventID)
	return result.node, result.created, nil
}

func (s *Service) commitPutFile(ctx context.Context, in putFileInput) (putFileResult, error) {
	var out putFileResult
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		nq := s.nodes.WithTx(tx)
		fq := s.files.WithTx(tx)
		lockedParent, err := nq.GetNodeForUpdate(ctx, in.parentID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpError(http.StatusNotFound, "parent folder not found")
			}
			return err
		}
		if lockedParent.DeletedAt.Valid || lockedParent.Kind == nodes.NodeKindFile || lockedParent.OwnerID != in.userID {
			return httpError(http.StatusNotFound, "parent folder not found")
		}
		existing, err := s.checkPutConditions(ctx, nq, in.parentID, in.name, in.cond)
		if err != nil {
			return err
		}
		if existing == nil {
			taken, err := caseInsensitiveSiblingExists(ctx, tx, in.parentID, in.name, 0)
			if err != nil {
				return err
			}
			if taken {
				return httpError(http.StatusConflict, "a file or folder with this name already exists")
			}
		}
		pol, err := s.policyFor(ctx, fq, in.parentID)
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
			shouldIndex = s.shouldIndexNew(pol, in.aiEnabled, in.autoIndex)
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
			ID: in.blobID, OwnerID: lockedParent.OwnerID, S3Key: in.key, SizeBytes: in.size, MimeType: in.mimeType,
		}); err != nil {
			return err
		}
		if err := fq.EnsureStorageUsage(ctx, lockedParent.OwnerID); err != nil {
			return err
		}
		if !isUpdate {
			node, searchEventID, ingestEventID, metadataEventID, err := s.createPutFileNode(ctx, nq, fq, in, lockedParent.OwnerID, status, profile, profileID)
			if err != nil {
				return err
			}
			out = putFileResult{
				node:            node,
				created:         true,
				searchEventID:   searchEventID,
				ingestEventID:   ingestEventID,
				metadataEventID: metadataEventID,
			}
			return nil
		}
		node, searchEventID, ingestEventID, metadataEventID, oldKeys, err := s.updatePutFileNode(ctx, nq, fq, in, existing.ID, lockedParent.OwnerID, status, profile, profileID)
		if err != nil {
			return err
		}
		out = putFileResult{
			node:            node,
			searchEventID:   searchEventID,
			ingestEventID:   ingestEventID,
			metadataEventID: metadataEventID,
			oldKeys:         oldKeys,
		}
		return nil
	})
	return out, err
}

func (s *Service) createPutFileNode(ctx context.Context, nq *nodes.Queries, fq *files.Queries, in putFileInput, ownerID int64, status files.IndexStatus, profile int64, profileID *int64) (nodes.Node, int64, int64, int64, error) {
	nodeID := s.id.Generate().Int64()
	versionID := s.id.Generate().Int64()
	node, err := nq.CreateFileNode(ctx, nodes.CreateFileNodeParams{
		ID: nodeID, ParentID: in.parentID, Name: in.name, VersionID: versionID, SizeBytes: in.size, MimeType: in.mimeType,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, 0, 0, 0, httpError(http.StatusConflict, "parent folder not found")
		}
		if pgconv.IsUniqueViolation(err) {
			return nodes.Node{}, 0, 0, 0, httpError(http.StatusConflict, "a file or folder with this name already exists")
		}
		return nodes.Node{}, 0, 0, 0, err
	}
	if _, err := fq.CreateFileVersion(ctx, files.CreateFileVersionParams{
		ID: versionID, NodeID: node.ID, BlobID: in.blobID, IngestProfileID: profileID,
		VersionNo: 1, IndexStatus: status, CreatedBy: in.userID,
	}); err != nil {
		return nodes.Node{}, 0, 0, 0, err
	}
	adjusted, err := fq.AdjustStorageUsage(ctx, files.AdjustStorageUsageParams{OwnerID: ownerID, Delta: in.size})
	if err != nil {
		return nodes.Node{}, 0, 0, 0, err
	}
	if adjusted == 0 {
		return nodes.Node{}, 0, 0, 0, errQuotaExceeded
	}
	searchEventID := s.id.Generate().Int64()
	if err := s.insertFileIndexEvent(ctx, fq, searchEventID, node.ID, ownerID, versionID); err != nil {
		return nodes.Node{}, 0, 0, 0, err
	}
	var ingestEventID int64
	if status == files.IndexStatusPending {
		ingestEventID = s.id.Generate().Int64()
		if err := s.insertFileIngestEvent(ctx, fq, ingestEventID, node.ID, ownerID, versionID, profile); err != nil {
			return nodes.Node{}, 0, 0, 0, err
		}
	}
	metadataEventID, err := metadata.QueueVersion(ctx, fq, s.id, node.ID, versionID, ownerID, "webdav")
	if err != nil {
		return nodes.Node{}, 0, 0, 0, err
	}
	if err := nq.BumpNodeModified(ctx, in.parentID); err != nil {
		return nodes.Node{}, 0, 0, 0, err
	}
	result, err := nq.GetNode(ctx, node.ID)
	if err != nil {
		return nodes.Node{}, 0, 0, 0, err
	}
	return result, searchEventID, ingestEventID, metadataEventID, nil
}

func (s *Service) updatePutFileNode(ctx context.Context, nq *nodes.Queries, fq *files.Queries, in putFileInput, existingID, ownerID int64, status files.IndexStatus, profile int64, profileID *int64) (nodes.Node, int64, int64, int64, []string, error) {
	if _, err := nq.GetNodeForUpdate(ctx, existingID); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	nextVersion, err := fq.NextVersionNo(ctx, existingID)
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	if err := fq.CarryNodeIndexedAt(ctx, existingID); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	versionID := s.id.Generate().Int64()
	if _, err := fq.CreateFileVersion(ctx, files.CreateFileVersionParams{
		ID: versionID, NodeID: existingID, BlobID: in.blobID, IngestProfileID: profileID,
		VersionNo: nextVersion, IndexStatus: status, CreatedBy: in.userID,
	}); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	if err := nq.SetCurrentVersion(ctx, nodes.SetCurrentVersionParams{NodeID: existingID, VersionID: versionID}); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	adjusted, err := fq.AdjustStorageUsage(ctx, files.AdjustStorageUsageParams{OwnerID: ownerID, Delta: in.size})
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	if adjusted == 0 {
		return nodes.Node{}, 0, 0, 0, nil, errQuotaExceeded
	}
	var oldKeys []string
	if !in.versioning {
		oldBlobs, err := fq.DeleteOldFileVersions(ctx, files.DeleteOldFileVersionsParams{NodeID: existingID, KeepVersionID: versionID})
		if err != nil {
			return nodes.Node{}, 0, 0, 0, nil, err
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
				return nodes.Node{}, 0, 0, 0, nil, err
			}
			if err := fq.DecrementStorageUsageByOwner(ctx, files.DecrementStorageUsageByOwnerParams{OwnerID: ownerID, Amount: oldSize}); err != nil {
				return nodes.Node{}, 0, 0, 0, nil, err
			}
		}
	}
	searchEventID := s.id.Generate().Int64()
	if err := s.insertFileIndexEvent(ctx, fq, searchEventID, existingID, ownerID, versionID); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	var ingestEventID int64
	if status == files.IndexStatusPending {
		ingestEventID = s.id.Generate().Int64()
		if err := s.insertFileIngestEvent(ctx, fq, ingestEventID, existingID, ownerID, versionID, profile); err != nil {
			return nodes.Node{}, 0, 0, 0, nil, err
		}
	}
	metadataEventID, err := metadata.QueueVersion(ctx, fq, s.id, existingID, versionID, ownerID, "webdav")
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	if err := nq.BumpNodeModified(ctx, in.parentID); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	result, err := nq.GetNode(ctx, existingID)
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	return result, searchEventID, ingestEventID, metadataEventID, oldKeys, nil
}
