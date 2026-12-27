package drive

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/metadata"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/jackc/pgx/v5"
)

var (
	errFileLocked     = errors.New("file is locked for editing")
	errNameTaken      = errors.New("name taken")
	errObjectNotFound = errors.New("object not found")
)

type UploadStartInput struct {
	UserID              int64
	ParentID            int64
	Name                string
	MimeType            string
	SizeBytes           int64
	SHA256              string
	Overwrite           bool
	IndexForSearch      *bool
	GenerateDescription *bool
}

type UploadStart struct {
	UploadID  int64
	URL       string
	Headers   map[string][]string
	ExpiresAt time.Time
}

type UploadCompleteResult struct {
	Node             nodes.Node
	IndexStatus      string
	ParentID         int64
	AlreadyCompleted bool
}

func (s *Service) StartUpload(ctx context.Context, input UploadStartInput) (UploadStart, error) {
	if input.SizeBytes < 0 {
		return UploadStart{}, httpError(http.StatusBadRequest, "invalid file size")
	}

	aiEnabled, autoIndex := true, true
	maxUploadBytes := int64(0)
	if s.admin != nil {
		loaded, err := s.admin.GetSettings(ctx)
		if err != nil {
			return UploadStart{}, httpError(http.StatusInternalServerError, "bad request")
		}
		aiEnabled = loaded.AI.Enabled
		autoIndex = loaded.AI.IndexNewUploadsByDefault
		maxUploadBytes = loaded.Storage.MaxUploadBytes
	}
	if maxUploadBytes > 0 && input.SizeBytes > maxUploadBytes {
		return UploadStart{}, httpError(http.StatusRequestEntityTooLarge, "file is too large")
	}

	mimeType := NormalizeMime(input.MimeType, input.Name)

	ok, err := s.nodes.CanWriteNode(ctx, nodes.CanWriteNodeParams{
		NodeID: input.ParentID,
		UserID: input.UserID,
	})
	if err != nil {
		return UploadStart{}, httpError(http.StatusInternalServerError, "unable to check write permissions")
	}
	if !ok {
		return UploadStart{}, httpError(http.StatusNotFound, "not found")
	}

	parent, err := s.nodes.GetNode(ctx, input.ParentID)
	if err != nil {
		return UploadStart{}, httpError(http.StatusInternalServerError, "unable to get parent node")
	}
	if parent.Kind == nodes.NodeKindFile {
		return UploadStart{}, httpError(http.StatusBadRequest, "not a folder")
	}

	pol, err := s.policyFor(ctx, s.files, input.ParentID)
	if err != nil {
		return UploadStart{}, httpError(http.StatusInternalServerError, "unable to get policy")
	}
	indexForSearch := aiEnabled && autoIndex
	switch pol.Mode {
	case files.IngestModeOff:
		indexForSearch = false
	case files.IngestModeManual:
		indexForSearch = false
		if input.IndexForSearch != nil {
			indexForSearch = *input.IndexForSearch
		}
	default:
		if input.IndexForSearch != nil {
			indexForSearch = *input.IndexForSearch
		}
	}
	if !aiEnabled || pol.Mode == files.IngestModeOff {
		indexForSearch = false
	}
	if err := pol.CheckSize(input.SizeBytes); err != nil {
		return UploadStart{}, httpError(http.StatusBadRequest, "file is too large")
	}
	if err := pol.CheckMime(mimeType); err != nil {
		return UploadStart{}, httpError(http.StatusBadRequest, "mime type is not allowed")
	}

	existing, err := s.nodes.GetChildByName(ctx, nodes.GetChildByNameParams{
		ParentID: input.ParentID,
		Name:     input.Name,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return UploadStart{}, httpError(http.StatusInternalServerError, "unable to get child by name")
	}
	if err == nil && (existing.Kind != nodes.NodeKindFile || !input.Overwrite) {
		return UploadStart{}, httpError(http.StatusForbidden, "name already exist")
	}
	if err == nil && existing.Kind == nodes.NodeKindFile {
		locked, lockErr := s.files.NodeHasActiveLock(ctx, existing.ID)
		if lockErr != nil {
			return UploadStart{}, httpError(http.StatusInternalServerError, "unable to create file upload")
		}
		if locked {
			return UploadStart{}, httpError(http.StatusConflict, "file is locked for editing")
		}
	}

	sessionID := s.id.Generate().Int64()
	key := BlobKey(input.UserID, s.id.Generate().Int64())
	expires := time.Now().Add(30 * time.Minute) // TODO: make configurable

	url, headers, err := s.storage.PresignPut(ctx, key, mimeType, input.SHA256, input.SizeBytes)
	if err != nil {
		return UploadStart{}, httpError(http.StatusInternalServerError, "unable to create presigned url")
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		fdb := s.files.WithTx(tx)
		if err := fdb.EnsureStorageUsage(ctx, parent.OwnerID); err != nil {
			return err
		}
		n, err := fdb.ReserveSpace(ctx, files.ReserveSpaceParams{
			Size:    input.SizeBytes,
			OwnerID: parent.OwnerID,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return errQuotaExceeded
		}
		_, err = fdb.CreateUploadSession(ctx, files.CreateUploadSessionParams{
			ID:                  sessionID,
			OwnerID:             parent.OwnerID,
			CreatedBy:           input.UserID,
			ParentID:            input.ParentID,
			Name:                input.Name,
			MimeType:            mimeType,
			Overwrite:           input.Overwrite,
			S3Key:               key,
			ReservedBytes:       input.SizeBytes,
			ExpiresAt:           pgconv.Timestamptz(expires),
			IndexForSearch:      indexForSearch,
			GenerateDescription: input.GenerateDescription,
		})
		return err
	})
	if err != nil {
		slog.Error("unable to create file upload", slog.String("error", err.Error()))
		return UploadStart{}, httpError(http.StatusInternalServerError, "unable to create file upload")
	}
	return UploadStart{
		UploadID:  sessionID,
		URL:       url,
		Headers:   headers,
		ExpiresAt: expires,
	}, nil
}

func (s *Service) CompleteUpload(ctx context.Context, userID, id int64) (UploadCompleteResult, error) {
	sess, err := s.loadSession(ctx, userID, id)
	if err != nil {
		return UploadCompleteResult{}, httpError(http.StatusInternalServerError, "unable to get upload session")
	}

	switch sess.Status {
	case files.UploadStatusCompleted:
		node, indexStatus, err := s.completedNode(ctx, sess)
		if err != nil {
			return UploadCompleteResult{}, httpError(http.StatusInternalServerError, "unable to get complete node")
		}
		return UploadCompleteResult{
			Node:             node,
			IndexStatus:      indexStatus,
			ParentID:         sess.ParentID,
			AlreadyCompleted: true,
		}, nil
	case files.UploadStatusActive:
	default:
		return UploadCompleteResult{}, httpError(http.StatusBadRequest, "upload is closed")
	}
	if time.Now().After(sess.ExpiresAt.Time) {
		return UploadCompleteResult{}, httpError(http.StatusBadRequest, "upload is expired")
	}
	ok, err := s.nodes.CanWriteNode(ctx, nodes.CanWriteNodeParams{
		NodeID: sess.ParentID,
		UserID: userID,
	})
	if err != nil {
		return UploadCompleteResult{}, httpError(http.StatusInternalServerError, "unable to check write permissions")
	}
	if !ok {
		return UploadCompleteResult{}, httpError(http.StatusNotFound, "not found")
	}

	obj, err := s.storage.Head(ctx, sess.S3Key)
	if err != nil {
		if errors.Is(err, errObjectNotFound) {
			return UploadCompleteResult{}, httpError(http.StatusNotFound, "upload incomplete")
		}
		return UploadCompleteResult{}, httpError(http.StatusInternalServerError, "unable to check object head")
	}

	if obj.Size != sess.ReservedBytes {
		if err := s.closeSession(ctx, id, files.UploadStatusFailed); err != nil {
			return UploadCompleteResult{}, httpError(http.StatusInternalServerError, "unable to close upload session")
		}
		return UploadCompleteResult{}, httpError(http.StatusForbidden, "size mismatch")
	}

	versioning := true
	if s.admin != nil {
		if loaded, settingsErr := s.admin.GetSettings(ctx); settingsErr == nil {
			versioning = loaded.Storage.Versioning
		}
	}
	var node nodes.Node
	var searchEventID, ingestEventID, metadataEventID int64
	var replacedKeys []string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, searchID, ingestID, metadataID, oldKeys, err := s.commit(ctx, s.files.WithTx(tx), s.nodes.WithTx(tx), sess, userID, obj.Size, versioning)
		if err != nil {
			return err
		}
		node = n
		searchEventID = searchID
		ingestEventID = ingestID
		metadataEventID = metadataID
		replacedKeys = oldKeys
		return nil
	})
	if err != nil {
		if errors.Is(err, errFileLocked) {
			return UploadCompleteResult{}, httpError(http.StatusConflict, "file is locked for editing")
		}
		return UploadCompleteResult{}, httpError(http.StatusForbidden, err.Error())
	}
	for _, key := range replacedKeys {
		if key == "" {
			continue
		}
		if err := s.storage.Delete(ctx, key); err != nil {
			slog.Warn("unable to delete replaced file version object", slog.String("key", key), slog.String("error", err.Error()))
		}
	}
	s.enqueue(ctx, s.queue, searchEventID)
	s.enqueue(ctx, s.ingestQueue, ingestEventID)
	s.enqueue(ctx, s.metadataQueue, metadataEventID)
	indexStatus, err := s.files.GetNodeIndexStatus(ctx, node.ID)
	if err != nil {
		slog.Warn("unable to load file index status", slog.Int64("node_id", node.ID), slog.String("error", err.Error()))
	}
	return UploadCompleteResult{
		Node:        node,
		IndexStatus: indexStatus,
		ParentID:    sess.ParentID,
	}, nil
}

func (s *Service) AbortUpload(ctx context.Context, userID, id int64) error {
	sess, err := s.loadSession(ctx, userID, id)
	if err != nil {
		return httpError(http.StatusInternalServerError, "unable to get upload session")
	}
	if err := s.closeSession(ctx, sess.ID, files.UploadStatusFailed); err != nil {
		return httpError(http.StatusInternalServerError, "unable to close upload session")
	}
	return nil
}

func (s *Service) loadSession(ctx context.Context, userID, id int64) (files.UploadSession, error) {
	sess, err := s.files.GetUploadSession(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return files.UploadSession{}, errors.New("not found")
	}
	if err != nil {
		return files.UploadSession{}, err
	}
	if sess.CreatedBy != userID {
		return files.UploadSession{}, errors.New("not found")
	}
	return sess, nil
}

func (s *Service) completedNode(ctx context.Context, sess files.UploadSession) (nodes.Node, string, error) {
	n, err := s.nodes.GetNode(ctx, *sess.NodeID)
	if err != nil {
		return nodes.Node{}, "", err
	}
	status, err := s.files.GetNodeIndexStatus(ctx, n.ID)
	if err != nil {
		return nodes.Node{}, "", err
	}
	return n, status, nil
}

func (s *Service) closeSession(ctx context.Context, id int64, status files.UploadStatus) error {
	var key string
	var closed bool

	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.files.WithTx(tx)
		sess, err := q.GetUploadSessionForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if sess.Status != files.UploadStatusActive {
			return nil
		}
		if err := q.ReleaseSpace(ctx, files.ReleaseSpaceParams{OwnerID: sess.OwnerID, Reserved: sess.ReservedBytes}); err != nil {
			return err
		}
		if err := q.CloseUploadSession(ctx, files.CloseUploadSessionParams{ID: id, Status: status}); err != nil {
			return err
		}
		key, closed = sess.S3Key, true
		return nil
	})
	if err != nil || !closed {
		return err
	}
	if err := s.storage.Delete(ctx, key); err != nil {
		slog.Warn("delete abandoned upload object", "key", key, "err", err)
	}
	return nil
}

func (s *Service) attachVersion(ctx context.Context, f *files.Queries, n *nodes.Queries, sess files.UploadSession, size int64, v files.CreateFileVersionParams, versioning bool) (nodes.Node, []string, error) {
	existing, err := n.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: sess.ParentID, Name: sess.Name})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		node, err := n.CreateFileNode(ctx, nodes.CreateFileNodeParams{
			ID:        s.id.Generate().Int64(),
			ParentID:  sess.ParentID,
			Name:      sess.Name,
			VersionID: v.ID,
			SizeBytes: size,
			MimeType:  sess.MimeType,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, nil, errors.New("not found")
		}
		if err != nil {
			return nodes.Node{}, nil, err
		}
		v.NodeID, v.VersionNo = node.ID, 1
		if _, err := f.CreateFileVersion(ctx, v); err != nil {
			return nodes.Node{}, nil, err
		}
		return node, nil, nil

	case err != nil:
		return nodes.Node{}, nil, err

	case existing.Kind == nodes.NodeKindFile && sess.Overwrite:
		locked, lockErr := f.NodeHasActiveLock(ctx, existing.ID)
		if lockErr != nil {
			return nodes.Node{}, nil, lockErr
		}
		if locked {
			return nodes.Node{}, nil, errFileLocked
		}
		if _, err := n.GetNodeForUpdate(ctx, existing.ID); err != nil {
			return nodes.Node{}, nil, err
		}
		next, err := f.NextVersionNo(ctx, existing.ID)
		if err != nil {
			return nodes.Node{}, nil, err
		}
		if err := f.CarryNodeIndexedAt(ctx, existing.ID); err != nil {
			return nodes.Node{}, nil, err
		}
		v.NodeID, v.VersionNo = existing.ID, next
		if _, err := f.CreateFileVersion(ctx, v); err != nil {
			return nodes.Node{}, nil, err
		}
		if err := n.SetCurrentVersion(ctx, nodes.SetCurrentVersionParams{NodeID: existing.ID, VersionID: v.ID}); err != nil {
			return nodes.Node{}, nil, err
		}
		var oldKeys []string
		if !versioning {
			oldBlobs, err := f.DeleteOldFileVersions(ctx, files.DeleteOldFileVersionsParams{
				NodeID: existing.ID, KeepVersionID: v.ID,
			})
			if err != nil {
				return nodes.Node{}, nil, err
			}
			if len(oldBlobs) > 0 {
				blobIDs := make([]int64, 0, len(oldBlobs))
				usageByOwner := make(map[int64]int64)
				for _, blob := range oldBlobs {
					blobIDs = append(blobIDs, blob.ID)
					usageByOwner[blob.OwnerID] += blob.SizeBytes
					oldKeys = append(oldKeys, blob.S3Key)
				}
				if err := f.DeleteBlobsByIDs(ctx, blobIDs); err != nil {
					return nodes.Node{}, nil, err
				}
				for ownerID, amount := range usageByOwner {
					if err := f.DecrementStorageUsageByOwner(ctx, files.DecrementStorageUsageByOwnerParams{
						OwnerID: ownerID, Amount: amount,
					}); err != nil {
						return nodes.Node{}, nil, err
					}
				}
			}
		}
		node, err := n.GetNode(ctx, existing.ID)
		return node, oldKeys, err

	default:
		return nodes.Node{}, nil, errNameTaken
	}
}

func (s *Service) commit(ctx context.Context, f *files.Queries, n *nodes.Queries, sess files.UploadSession, userID, size int64, versioning bool) (nodes.Node, int64, int64, int64, []string, error) {
	locked, err := f.GetUploadSessionForUpdate(ctx, sess.ID)
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	switch locked.Status {
	case files.UploadStatusCompleted:
		node, err := n.GetNode(ctx, *locked.NodeID)
		return node, 0, 0, 0, nil, err
	case files.UploadStatusActive:
	default:
		return nodes.Node{}, 0, 0, 0, nil, errors.New("upload is closed")
	}

	pol, err := s.policyFor(ctx, f, sess.ParentID)
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	isUpdate := false
	if existing, existingErr := n.GetChildByName(ctx, nodes.GetChildByNameParams{
		ParentID: sess.ParentID,
		Name:     sess.Name,
	}); existingErr == nil && existing.Kind == nodes.NodeKindFile && sess.Overwrite {
		isUpdate = true
	}

	blobID, versionID := s.id.Generate().Int64(), s.id.Generate().Int64()
	_, err = f.CreateBlob(ctx, files.CreateBlobParams{
		ID:        blobID,
		OwnerID:   sess.OwnerID,
		S3Key:     sess.S3Key,
		SizeBytes: size,
		MimeType:  sess.MimeType,
	})
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}

	status, profile := files.IndexStatusSkipped, pol.ProfileID
	shouldIndex := false
	if isUpdate {
		shouldIndex = s.shouldReingest(ctx, f, sess.OwnerID, pol)
	} else {
		shouldIndex = sess.IndexForSearch && (pol.Mode == files.IngestModeAuto || pol.Mode == files.IngestModeManual)
	}
	if shouldIndex {
		status = files.IndexStatusPending
		if profile == 0 {
			defaultProfile, err := f.EnsureDefaultIngestProfile(ctx, files.EnsureDefaultIngestProfileParams{
				OwnerID: sess.OwnerID,
				Config:  ingest.DefaultProfileConfigJSON(),
			})
			if err != nil {
				return nodes.Node{}, 0, 0, 0, nil, err
			}
			profile = defaultProfile.ID
		}
	}
	var profileID *int64
	if profile > 0 {
		profileID = &profile
	}

	node, replacedKeys, err := s.attachVersion(ctx, f, n, sess, size, files.CreateFileVersionParams{
		ID:                  versionID,
		BlobID:              blobID,
		IngestProfileID:     profileID,
		IndexStatus:         status,
		CreatedBy:           userID,
		GenerateDescription: sess.GenerateDescription,
	}, versioning)
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}

	err = f.CommitSpace(ctx, files.CommitSpaceParams{OwnerID: sess.OwnerID, Actual: size, Reserved: sess.ReservedBytes})
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	if err := f.CompleteUploadSession(ctx, files.CompleteUploadSessionParams{ID: sess.ID, NodeID: node.ID}); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}

	searchEventID := s.id.Generate().Int64()
	searchPayload, _ := json.Marshal(map[string]int64{"node_id": node.ID, "version_id": versionID, "owner_id": node.OwnerID})
	if err := f.InsertOutbox(ctx, files.InsertOutboxParams{
		ID:          searchEventID,
		EventType:   search.EventFileIndex,
		AggregateID: node.ID,
		Payload:     searchPayload,
	}); err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}

	var ingestEventID int64
	if status == files.IndexStatusPending {
		ingestEventID = s.id.Generate().Int64()
		payload, _ := json.Marshal(map[string]int64{
			"node_id":    node.ID,
			"version_id": versionID,
			"owner_id":   node.OwnerID,
			"profile_id": profile,
		})
		if err := f.InsertOutbox(ctx, files.InsertOutboxParams{
			ID:          ingestEventID,
			EventType:   ingest.EventFileIngest,
			AggregateID: node.ID,
			Payload:     payload,
		}); err != nil {
			return nodes.Node{}, 0, 0, 0, nil, err
		}
	}
	metadataEventID, err := metadata.QueueVersion(ctx, f, s.id, node.ID, versionID, node.OwnerID, "upload")
	if err != nil {
		return nodes.Node{}, 0, 0, 0, nil, err
	}
	return node, searchEventID, ingestEventID, metadataEventID, replacedKeys, nil
}
