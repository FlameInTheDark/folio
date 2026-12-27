package wopi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"

	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/metadata"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

func (e *Entity) PutFile(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(ErrInvalidFileID)
	}
	if !strings.EqualFold(strings.TrimSpace(c.Get("X-WOPI-Override")), "PUT") {
		return c.Status(fiber.StatusNotImplemented).SendString(ErrUnsupportedOperation)
	}
	auth, status, message := e.authenticate(c, nodeID, true)
	if status != 0 {
		return c.Status(status).SendString(message)
	}
	blob, err := e.files.GetNodeBlob(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(ErrFileNotFound)
	}
	ingestData, err := e.files.GetFileIngestData(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(ErrFileNotFound)
	}
	originalVersion := int64(0)
	if auth.node.CurrentVersionID != nil {
		originalVersion = *auth.node.CurrentVersionID
	}
	if parseWopiTimestamp(c.Get("X-COOL-WOPI-Timestamp"), auth.node.ModifiedAt) {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"COOLStatusCode": 1010})
	}
	lockHeader := strings.TrimSpace(c.Get("X-WOPI-Lock"))
	currentLock, active, err := activeLock(c.Context(), e.pool, nodeID, false)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(ErrUnableToCheckLock)
	}
	if active {
		if currentLock.Source != nodelocks.SourceWOPI || lockHeader == "" || lockHeader != currentLock.Token {
			return writeLockConflict(c, currentLock.Token, ErrLockMismatch)
		}
	} else if blob.SizeBytes > 0 {
		return writeLockConflict(c, "", ErrFileMustBeLocked)
	}
	reingest := false
	if e.admin != nil && auth.node.ParentID != nil {
		if settings, settingsErr := e.admin.GetSettings(c.Context()); settingsErr == nil {
			if rows, policyErr := e.files.ListPolicyChain(c.Context(), *auth.node.ParentID); policyErr == nil {
				pol := ingest.ResolveFolderReingestPolicy(rows)
				userEnabled, _ := e.files.GetUserReingestOnUpdate(c.Context(), auth.node.OwnerID)
				reingest = ingest.AutoReingestEnabled(settings.AI.Enabled, settings.AI.ReingestOnUpdate, pol.Mode, pol.ReingestOnUpdate, userEnabled)
			}
		}
	}
	versionStatus := files.IndexStatusSkipped
	if reingest {
		versionStatus = files.IndexStatusPending
	}
	maxBytes := e.maxFileBytes(c.Context())
	if rawLen := strings.TrimSpace(c.Get(fiber.HeaderContentLength)); rawLen != "" {
		if parsedLen, err := strconv.ParseInt(rawLen, 10, 64); err == nil && parsedLen > maxBytes {
			return c.Status(fiber.StatusRequestEntityTooLarge).SendString(ErrFileTooLarge)
		}
	}

	blobID := e.id.Generate().Int64()
	newVersionID := e.id.Generate().Int64()
	newKey := fmt.Sprintf("blobs/%d/%d", auth.node.OwnerID, blobID)

	var reader io.Reader
	if stream := c.BodyStream(); stream != nil {
		reader = stream
	} else {
		reader = bytes.NewReader(c.Body())
	}
	counter := &countingReader{r: io.LimitReader(reader, maxBytes+1)}
	if err := e.storage.Put(c.Context(), newKey, counter); err != nil {
		_ = e.storage.Delete(context.Background(), newKey)
		slog.Warn("unable to store WOPI upload", slog.Int64("node_id", nodeID), slog.String("error", err.Error()))
		return c.Status(fiber.StatusInternalServerError).SendString(ErrUnableToStoreFile)
	}
	if counter.n > maxBytes {
		_ = e.storage.Delete(context.Background(), newKey)
		return c.Status(fiber.StatusRequestEntityTooLarge).SendString(ErrFileTooLarge)
	}

	var oldKeys []string
	var indexEventID, ingestEventID, metadataEventID int64
	mimeType := blob.MimeType
	if mimeType == "" {
		if auth.node.MimeType != nil {
			mimeType = *auth.node.MimeType
		}
	}
	versioning := true
	if e.admin != nil {
		if loaded, err := e.admin.GetSettings(c.Context()); err == nil {
			versioning = loaded.Storage.Versioning
		}
	}
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		nq := e.nodes.WithTx(tx)
		lockedNode, err := nq.GetNodeForUpdate(c.Context(), nodeID)
		if err != nil {
			return err
		}
		lockedVersion := int64(0)
		if lockedNode.CurrentVersionID != nil {
			lockedVersion = *lockedNode.CurrentVersionID
		}
		if lockedVersion != originalVersion {
			return errTimestampConflict
		}
		if parseWopiTimestamp(c.Get("X-COOL-WOPI-Timestamp"), lockedNode.ModifiedAt) {
			return errTimestampConflict
		}
		txLock, txActive, err := activeLock(c.Context(), tx, nodeID, true)
		if err != nil {
			return err
		}
		if txActive {
			if txLock.Source != nodelocks.SourceWOPI || lockHeader == "" || lockHeader != txLock.Token {
				return lockConflictError{current: txLock.Token}
			}
		} else if blob.SizeBytes > 0 {
			return lockConflictError{current: ""}
		}
		fq := e.files.WithTx(tx)
		if _, err := fq.CreateBlob(c.Context(), files.CreateBlobParams{
			ID: blobID, OwnerID: auth.node.OwnerID, S3Key: newKey, SizeBytes: counter.n, MimeType: mimeType,
		}); err != nil {
			return err
		}
		versionNo, err := fq.NextVersionNo(c.Context(), nodeID)
		if err != nil {
			return err
		}
		if err := fq.CarryNodeIndexedAt(c.Context(), nodeID); err != nil {
			return err
		}
		if _, err := fq.CreateFileVersion(c.Context(), files.CreateFileVersionParams{
			ID: newVersionID, NodeID: nodeID, BlobID: blobID, IngestProfileID: ingestData.IngestProfileID,
			VersionNo: versionNo, IndexStatus: versionStatus, CreatedBy: auth.claims.UserID,
			GenerateDescription: ingestData.GenerateDescription,
		}); err != nil {
			return err
		}
		if err := nq.SetCurrentVersion(c.Context(), nodes.SetCurrentVersionParams{NodeID: nodeID, VersionID: newVersionID}); err != nil {
			return err
		}
		if err := fq.EnsureStorageUsage(c.Context(), auth.node.OwnerID); err != nil {
			return err
		}
		adjusted, err := fq.AdjustStorageUsage(c.Context(), files.AdjustStorageUsageParams{OwnerID: auth.node.OwnerID, Delta: counter.n})
		if err != nil {
			return err
		}
		if adjusted == 0 {
			return errQuotaExceeded
		}
		if !versioning {
			oldBlobs, err := fq.DeleteOldFileVersions(c.Context(), files.DeleteOldFileVersionsParams{NodeID: nodeID, KeepVersionID: newVersionID})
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
				if err := fq.DeleteBlobsByIDs(c.Context(), ids); err != nil {
					return err
				}
				if err := fq.DecrementStorageUsageByOwner(c.Context(), files.DecrementStorageUsageByOwnerParams{OwnerID: auth.node.OwnerID, Amount: oldSize}); err != nil {
					return err
				}
			}
		}
		indexEventID = e.id.Generate().Int64()
		payload, _ := json.Marshal(map[string]any{
			"node_id": nodeID, "owner_id": auth.node.OwnerID, "version_id": newVersionID,
		})
		if err := fq.InsertOutbox(c.Context(), files.InsertOutboxParams{
			ID: indexEventID, EventType: "file_index", AggregateID: nodeID, Payload: payload,
		}); err != nil {
			return err
		}
		if reingest {
			ingestEventID = e.id.Generate().Int64()
			if err := fq.InsertOutbox(c.Context(), files.InsertOutboxParams{
				ID: ingestEventID, EventType: "file_ingest", AggregateID: nodeID, Payload: payload,
			}); err != nil {
				return err
			}
		}
		metadataEventID, err = metadata.QueueVersion(c.Context(), fq, e.id, nodeID, newVersionID, auth.node.OwnerID, "wopi")
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		_ = e.storage.Delete(context.Background(), newKey)
		var lockErr lockConflictError
		switch {
		case errors.As(err, &lockErr):
			return writeLockConflict(c, lockErr.current, ErrLockMismatch)
		case errors.Is(err, errTimestampConflict):
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"COOLStatusCode": 1010})
		case errors.Is(err, errQuotaExceeded):
			return c.Status(fiber.StatusRequestEntityTooLarge).SendString(ErrStorageQuotaExceeded)
		default:
			slog.Error("unable to commit WOPI save", slog.Int64("node_id", nodeID), slog.String("error", err.Error()))
			return c.Status(fiber.StatusInternalServerError).SendString(ErrUnableToSaveFile)
		}
	}
	for _, key := range oldKeys {
		if key != "" {
			_ = e.storage.Delete(context.Background(), key)
		}
	}
	if e.queue != nil && indexEventID != 0 {
		if err := e.queue.Enqueue(c.Context(), strconv.FormatInt(indexEventID, 10)); err != nil {
			slog.Warn("unable to enqueue WOPI search event", slog.String("error", err.Error()))
		}
	}
	if e.ingestQueue != nil && ingestEventID != 0 {
		if err := e.ingestQueue.Enqueue(c.Context(), strconv.FormatInt(ingestEventID, 10)); err != nil {
			slog.Warn("unable to enqueue WOPI ingest event", slog.String("error", err.Error()))
		}
	}
	if e.metadataQueue != nil && metadataEventID != 0 {
		if err := e.metadataQueue.Enqueue(c.Context(), strconv.FormatInt(metadataEventID, 10)); err != nil {
			slog.Warn("unable to enqueue WOPI metadata event", slog.String("error", err.Error()))
		}
	}
	c.Set("X-WOPI-ItemVersion", strconv.FormatInt(newVersionID, 10))
	return c.SendStatus(fiber.StatusOK)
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
