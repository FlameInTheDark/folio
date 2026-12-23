package files

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var errorFileLocked = errors.New(ErrFileLocked)

func cleanName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || len(n) > 255 || n == "." || n == ".." || !utf8.ValidString(n) {
		return "", errors.New("invalid name")
	}
	if strings.ContainsAny(n, "/\\\x00") {
		return "", errors.New("invalid name")

	}
	return n, nil
}

func normalizeMime(m, name string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	if m == "" {
		m = mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	}
	if i := strings.IndexByte(m, ';'); i >= 0 {
		m = strings.TrimSpace(m[:i])
	}
	if m == "" {
		return "application/octet-stream"
	}
	return m
}

func blobKey(userId, blobId int64) string {
	return "blobs/" + strconv.FormatInt(userId, 10) + "/" + strconv.FormatInt(blobId, 10)
}

func isUnique(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func idParam(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func (e *Entity) loadSession(ctx context.Context, userID, id int64) (files.UploadSession, error) {
	sess, err := e.files.GetUploadSession(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return files.UploadSession{}, errors.New(ErrNotFound)
	}
	if err != nil {
		return files.UploadSession{}, err
	}
	if sess.CreatedBy != userID {
		return files.UploadSession{}, errors.New(ErrNotFound)
	}
	return sess, nil
}

func (e *Entity) completedNode(ctx context.Context, sess files.UploadSession) (*FileItem, error) {
	n, err := e.nodes.GetNode(ctx, *sess.NodeID)
	if err != nil {
		return nil, err
	}
	status, err := e.files.GetNodeIndexStatus(ctx, n.ID)
	if err != nil {
		return nil, err
	}
	item := toFileItem(n, status)
	return &item, nil
}

func (e *Entity) closeSession(ctx context.Context, id int64, status files.UploadStatus) error {
	var key string
	var closed bool

	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		q := e.files.WithTx(tx)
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

	if err := e.storage.Delete(ctx, key); err != nil {
		slog.Warn("delete abandoned upload object", "key", key, "err", err)
	}
	return nil
}

func (e *Entity) attachVersion(ctx context.Context, f *files.Queries, n *nodes.Queries, sess files.UploadSession, size int64, v files.CreateFileVersionParams, versioning bool) (nodes.Node, []string, error) {
	existing, err := n.GetChildByName(ctx, nodes.GetChildByNameParams{ParentID: sess.ParentID, Name: sess.Name})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		node, err := n.CreateFileNode(ctx, nodes.CreateFileNodeParams{
			ID:        e.id.Generate().Int64(),
			ParentID:  sess.ParentID,
			Name:      sess.Name,
			VersionID: v.ID,
			SizeBytes: size,
			MimeType:  sess.MimeType,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, nil, errors.New(ErrNotFound)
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
			return nodes.Node{}, nil, errorFileLocked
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
		return nodes.Node{}, nil, errors.New(ErrNameTaken)
	}
}

func (e *Entity) commit(ctx context.Context, f *files.Queries, n *nodes.Queries, sess files.UploadSession, userID, size int64, versioning bool) (nodes.Node, int64, int64, []string, error) {
	locked, err := f.GetUploadSessionForUpdate(ctx, sess.ID)
	if err != nil {
		return nodes.Node{}, 0, 0, nil, err
	}
	switch locked.Status {
	case files.UploadStatusCompleted:
		node, err := n.GetNode(ctx, *locked.NodeID)
		return node, 0, 0, nil, err
	case files.UploadStatusActive:
	default:
		return nodes.Node{}, 0, 0, nil, errors.New(ErrUploadClosed)
	}

	pol, err := e.policyFor(ctx, f, sess.ParentID)
	if err != nil {
		return nodes.Node{}, 0, 0, nil, err
	}
	isUpdate := false
	if existing, existingErr := n.GetChildByName(ctx, nodes.GetChildByNameParams{
		ParentID: sess.ParentID,
		Name:     sess.Name,
	}); existingErr == nil && existing.Kind == nodes.NodeKindFile && sess.Overwrite {
		isUpdate = true
	}

	blobID, versionID := e.id.Generate().Int64(), e.id.Generate().Int64()
	_, err = f.CreateBlob(ctx, files.CreateBlobParams{
		ID:        blobID,
		OwnerID:   sess.OwnerID,
		S3Key:     sess.S3Key,
		SizeBytes: size,
		MimeType:  sess.MimeType,
	})
	if err != nil {
		return nodes.Node{}, 0, 0, nil, err
	}

	status, profile := files.IndexStatusSkipped, pol.ProfileID
	shouldIndex := false
	if isUpdate {
		shouldIndex = e.autoReingestOnUpdateWithPolicy(ctx, f, sess.OwnerID, pol)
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
				return nodes.Node{}, 0, 0, nil, err
			}
			profile = defaultProfile.ID
		}
	}
	var profileID *int64
	if profile > 0 {
		profileID = &profile
	}

	node, replacedKeys, err := e.attachVersion(ctx, f, n, sess, size, files.CreateFileVersionParams{
		ID:                  versionID,
		BlobID:              blobID,
		IngestProfileID:     profileID,
		IndexStatus:         status,
		CreatedBy:           userID,
		GenerateDescription: sess.GenerateDescription,
	}, versioning)
	if err != nil {
		return nodes.Node{}, 0, 0, nil, err
	}

	err = f.CommitSpace(ctx, files.CommitSpaceParams{OwnerID: sess.OwnerID, Actual: size, Reserved: sess.ReservedBytes})
	if err != nil {
		return nodes.Node{}, 0, 0, nil, err
	}
	if err := f.CompleteUploadSession(ctx, files.CompleteUploadSessionParams{ID: sess.ID, NodeID: node.ID}); err != nil {
		return nodes.Node{}, 0, 0, nil, err
	}

	searchEventID := e.id.Generate().Int64()
	searchPayload, _ := json.Marshal(map[string]int64{"node_id": node.ID, "version_id": versionID, "owner_id": node.OwnerID})
	if err := f.InsertOutbox(ctx, files.InsertOutboxParams{
		ID:          searchEventID,
		EventType:   search.EventFileIndex,
		AggregateID: node.ID,
		Payload:     searchPayload,
	}); err != nil {
		return nodes.Node{}, 0, 0, nil, err
	}

	var ingestEventID int64
	if status == files.IndexStatusPending {
		ingestEventID = e.id.Generate().Int64()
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
			return nodes.Node{}, 0, 0, nil, err
		}
	}
	return node, searchEventID, ingestEventID, replacedKeys, nil
}
