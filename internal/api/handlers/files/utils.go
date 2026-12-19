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

	"github.com/FlameInTheDark/filo/internal/database/files"
	"github.com/FlameInTheDark/filo/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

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
	item := toFileItem(n)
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

func (e *Entity) attachVersion(ctx context.Context, f *files.Queries, n *nodes.Queries, sess files.UploadSession, size int64, v files.CreateFileVersionParams) (nodes.Node, error) {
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
			return nodes.Node{}, errors.New(ErrNotFound)
		}
		if err != nil {
			return nodes.Node{}, err
		}
		v.NodeID, v.VersionNo = node.ID, 1
		if _, err := f.CreateFileVersion(ctx, v); err != nil {
			return nodes.Node{}, err
		}
		return node, nil

	case err != nil:
		return nodes.Node{}, err

	case existing.Kind == nodes.NodeKindFile && sess.Overwrite:
		if _, err := n.GetNodeForUpdate(ctx, existing.ID); err != nil {
			return nodes.Node{}, err
		}
		next, err := f.NextVersionNo(ctx, existing.ID)
		if err != nil {
			return nodes.Node{}, err
		}
		v.NodeID, v.VersionNo = existing.ID, next
		if _, err := f.CreateFileVersion(ctx, v); err != nil {
			return nodes.Node{}, err
		}
		if err := n.SetCurrentVersion(ctx, nodes.SetCurrentVersionParams{NodeID: existing.ID, VersionID: v.ID}); err != nil {
			return nodes.Node{}, err
		}
		return n.GetNode(ctx, existing.ID)

	default:
		return nodes.Node{}, errors.New(ErrNameTaken)
	}
}

func (e *Entity) commit(ctx context.Context, f *files.Queries, n *nodes.Queries, sess files.UploadSession, userID, size int64) (nodes.Node, error) {
	locked, err := f.GetUploadSessionForUpdate(ctx, sess.ID)
	if err != nil {
		return nodes.Node{}, err
	}
	switch locked.Status {
	case files.UploadStatusCompleted:
		return n.GetNode(ctx, *locked.NodeID)
	case files.UploadStatusActive:
	default:
		return nodes.Node{}, errors.New(ErrUploadClosed)
	}

	pol, err := e.policyFor(ctx, f, sess.ParentID)
	if err != nil {
		return nodes.Node{}, err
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
		return nodes.Node{}, err
	}

	status, profile := files.IndexStatusSkipped, pol.ProfileID
	if pol.Mode == files.IngestModeAuto {
		status = files.IndexStatusPending
	}
	var profileID *int64
	if profile > 0 {
		profileID = &profile
	}

	node, err := e.attachVersion(ctx, f, n, sess, size, files.CreateFileVersionParams{
		ID:              versionID,
		BlobID:          blobID,
		IngestProfileID: profileID,
		IndexStatus:     status,
		CreatedBy:       userID,
	})
	if err != nil {
		return nodes.Node{}, err
	}

	err = f.CommitSpace(ctx, files.CommitSpaceParams{OwnerID: sess.OwnerID, Actual: size, Reserved: sess.ReservedBytes})
	if err != nil {
		return nodes.Node{}, err
	}
	if err := f.CompleteUploadSession(ctx, files.CompleteUploadSessionParams{ID: sess.ID, NodeID: node.ID}); err != nil {
		return nodes.Node{}, err
	}

	if status == files.IndexStatusPending {
		payload, _ := json.Marshal(map[string]int64{"version_id": versionID, "profile_id": profile})
		err = f.InsertOutbox(ctx, files.InsertOutboxParams{
			ID:          e.id.Generate().Int64(),
			EventType:   "ingest_requested",
			AggregateID: versionID,
			Payload:     payload,
		})
		if err != nil {
			return nodes.Node{}, err
		}
	}
	return node, nil
}
