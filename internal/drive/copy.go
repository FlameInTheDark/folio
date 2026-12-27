package drive

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/metadata"
	"github.com/jackc/pgx/v5"
)

// Copy duplicates a file or folder subtree. Source ACLs, share links, old
// versions, descriptions, and folder policies are not copied; copied files
// become new version-1 files using the destination folder policy.
func (s *Service) Copy(ctx context.Context, userID int64, src nodes.Node, destParent nodes.Node, destName string, noOverwrite, noRecursive bool) (bool, error) {
	if src.Kind == nodes.NodeKindRoot {
		return false, httpError(http.StatusForbidden, "the root cannot be copied")
	}
	if err := ValidateName(destName); err != nil {
		return false, err
	}
	var created bool
	var copiedKeys []string
	var searchEventIDs, ingestEventIDs, metadataEventIDs []int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		nq := s.nodes.WithTx(tx)
		fq := s.files.WithTx(tx)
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
			return httpError(http.StatusConflict, "cannot copy a folder into itself")
		}
		if err := s.rejectWopiLocks(ctx, tx, lockedSrc.ID, true); err != nil {
			return err
		}
		existing, err := nq.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: parent.ID, Name: destName})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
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
		taken, err := caseInsensitiveSiblingExists(ctx, tx, parent.ID, destName, 0)
		if err != nil {
			return err
		}
		if taken {
			return httpError(http.StatusConflict, "a file or folder with this name already exists")
		}

		pol, err := s.policyFor(ctx, fq, parent.ID)
		if err != nil {
			return err
		}
		aiEnabled, autoIndex, _, _, _ := s.aiSettings(ctx)
		shouldIndex := s.shouldIndexNew(pol, aiEnabled, autoIndex)
		status := files.IndexStatusSkipped
		profile := int64(0)
		if shouldIndex {
			status = files.IndexStatusPending
			profile, err = s.resolveIngestProfile(ctx, fq, parent.OwnerID, pol)
			if err != nil {
				return err
			}
		}
		var profileID *int64
		if profile > 0 {
			profileID = &profile
		}

		subtree, err := nq.ListAllSubtreeNodes(ctx, lockedSrc.Path)
		if err != nil {
			return err
		}
		// The root source node may have been refreshed by the lock query above.
		for i := range subtree {
			if subtree[i].ID == lockedSrc.ID {
				subtree[i] = lockedSrc
				break
			}
		}

		newIDs := make(map[int64]int64, len(subtree))
		var totalBytes int64
		for _, old := range subtree {
			isRoot := old.ID == lockedSrc.ID
			if !isRoot && noRecursive && lockedSrc.Kind != nodes.NodeKindFile {
				// A depth-0 copy of a collection copies only the collection.
				continue
			}
			newParentID := parent.ID
			name := old.Name
			if isRoot {
				name = destName
			} else {
				if err := ValidateName(old.Name); err != nil {
					return err
				}
				mapped, ok := newIDs[*old.ParentID]
				if !ok {
					return httpError(http.StatusInternalServerError, "copy parent missing")
				}
				newParentID = mapped
			}

			if old.Kind == nodes.NodeKindFolder {
				createdFolder, err := nq.CreateFolder(ctx, nodes.CreateFolderParams{
					ID: s.id.Generate().Int64(), ParentID: newParentID, Name: name,
				})
				if err != nil {
					if pgconv.IsUniqueViolation(err) {
						return httpError(http.StatusConflict, "a file or folder with this name already exists")
					}
					return err
				}
				newIDs[old.ID] = createdFolder.ID
				continue
			}

			// File: duplicate the current blob and create a version-1 copy.
			oldBlob, err := fq.GetNodeBlob(ctx, old.ID)
			if err != nil {
				return err
			}
			blobID := s.id.Generate().Int64()
			newKey := BlobKey(parent.OwnerID, blobID)
			if err := s.storage.Copy(ctx, oldBlob.S3Key, newKey); err != nil {
				return err
			}
			copiedKeys = append(copiedKeys, newKey)
			mimeType := oldBlob.MimeType
			if mimeType == "" {
				mimeType = "application/octet-stream"
			}
			if _, err := fq.CreateBlob(ctx, files.CreateBlobParams{
				ID: blobID, OwnerID: parent.OwnerID, S3Key: newKey,
				SizeBytes: oldBlob.SizeBytes, MimeType: mimeType,
			}); err != nil {
				return err
			}
			nodeID := s.id.Generate().Int64()
			versionID := s.id.Generate().Int64()
			createdNode, err := nq.CreateFileNode(ctx, nodes.CreateFileNodeParams{
				ID: nodeID, ParentID: newParentID, Name: name,
				VersionID: versionID, SizeBytes: oldBlob.SizeBytes, MimeType: mimeType,
			})
			if err != nil {
				return err
			}
			newIDs[old.ID] = createdNode.ID
			if _, err := fq.CreateFileVersion(ctx, files.CreateFileVersionParams{
				ID: versionID, NodeID: createdNode.ID, BlobID: blobID,
				IngestProfileID: profileID, VersionNo: 1, IndexStatus: status, CreatedBy: userID,
			}); err != nil {
				return err
			}
			totalBytes += oldBlob.SizeBytes
			searchID := s.id.Generate().Int64()
			if err := s.insertFileIndexEvent(ctx, fq, searchID, createdNode.ID, parent.OwnerID, versionID); err != nil {
				return err
			}
			searchEventIDs = append(searchEventIDs, searchID)
			if status == files.IndexStatusPending {
				ingestID := s.id.Generate().Int64()
				if err := s.insertFileIngestEvent(ctx, fq, ingestID, createdNode.ID, parent.OwnerID, versionID, profile); err != nil {
					return err
				}
				ingestEventIDs = append(ingestEventIDs, ingestID)
			}
			metadataID, err := metadata.QueueVersion(ctx, fq, s.id, createdNode.ID, versionID, parent.OwnerID, "copy")
			if err != nil {
				return err
			}
			metadataEventIDs = append(metadataEventIDs, metadataID)
		}
		if totalBytes > 0 {
			if err := fq.EnsureStorageUsage(ctx, parent.OwnerID); err != nil {
				return err
			}
			adjusted, err := fq.AdjustStorageUsage(ctx, files.AdjustStorageUsageParams{OwnerID: parent.OwnerID, Delta: totalBytes})
			if err != nil {
				return err
			}
			if adjusted == 0 {
				return errQuotaExceeded
			}
		}
		if err := nq.BumpNodeModified(ctx, parent.ID); err != nil {
			return err
		}
		created = err == nil && existing.ID == 0
		return nil
	})
	if err != nil {
		for _, key := range copiedKeys {
			_ = s.storage.Delete(context.Background(), key)
		}
		switch {
		case errors.Is(err, errQuotaExceeded):
			return false, httpError(http.StatusInsufficientStorage, "storage quota exceeded")
		default:
			var de *Error
			if errors.As(err, &de) {
				return false, de
			}
			return false, unexpected(err, "copy file")
		}
	}
	s.enqueueAll(ctx, s.queue, searchEventIDs)
	s.enqueueAll(ctx, s.ingestQueue, ingestEventIDs)
	s.enqueueAll(ctx, s.metadataQueue, metadataEventIDs)
	return created, nil
}
