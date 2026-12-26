package files

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/database/storageeusage"
	"github.com/FlameInTheDark/folio/internal/notifications"
	storagepkg "github.com/FlameInTheDark/folio/internal/storage"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// StartUpload
// @ID startUpload
// @Summary      Start an upload
// @Description  Checks access, folder rules and quota, reserves space, and returns a presigned PUT URL. Send the file bytes to that URL with the returned method and headers, then call the complete endpoint.
// @Tags         files
// @Accept       json
// @Produce      json
// @Param        request  body      StartUploadRequest  true  "Upload request"
// @Success      201      {object}  StartUploadResponse
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      409      {object}  api.ApiErrorResponse
// @Failure      413      {object}  api.ApiErrorResponse
// @Failure      415      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /files/uploads [post]
func (e *Entity) StartUpload(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	param := new(StartUploadRequest)

	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}

	name, err := cleanName(param.Name)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrIncorrectName)
	}

	if param.SizeBytes < 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidSize)
	}

	settings := adminSettings{}
	if e.admin != nil {
		loaded, err := e.admin.GetSettings(c.Context())
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrBadRequest)
		}
		settings.AIEnabled = loaded.AI.Enabled
		settings.AutoIndex = loaded.AI.IndexNewUploadsByDefault
		settings.MaxUploadBytes = loaded.Storage.MaxUploadBytes
		settings.Versioning = loaded.Storage.Versioning
	} else {
		settings.AIEnabled = true
		settings.AutoIndex = true
		settings.Versioning = true
	}
	if settings.MaxUploadBytes > 0 && param.SizeBytes > settings.MaxUploadBytes {
		return api.Error(c, fiber.StatusRequestEntityTooLarge, ErrTooLarge)
	}

	mimeType := normalizeMime(param.MimeType, name)

	ok, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{
		NodeID: param.ParentID,
		UserID: uid,
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}

	if !ok {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}

	parent, err := e.nodes.GetNode(c.Context(), param.ParentID)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
	}
	if parent.Kind == nodes.NodeKindFile {
		return api.Error(c, fiber.StatusBadRequest, ErrNotAFolder)
	}

	pol, err := e.policyFor(c.Context(), e.files, param.ParentID)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetPolicy)
	}
	indexForSearch := settings.AIEnabled && settings.AutoIndex
	switch pol.Mode {
	case files.IngestModeOff:
		indexForSearch = false
	case files.IngestModeManual:
		indexForSearch = false
		if param.IndexForSearch != nil {
			indexForSearch = *param.IndexForSearch
		}
	default:
		if param.IndexForSearch != nil {
			indexForSearch = *param.IndexForSearch
		}
	}
	if !settings.AIEnabled || pol.Mode == files.IngestModeOff {
		indexForSearch = false
	}
	if err := pol.Allow(param.SizeBytes, mimeType); err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}

	existing, err := e.nodes.GetChildByName(c.Context(), nodes.GetChildByNameParams{
		ParentID: param.ParentID,
		Name:     name,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetChildByName)
	}
	if err == nil && (existing.Kind != nodes.NodeKindFile || !param.Overwrite) {
		return api.Error(c, fiber.StatusForbidden, ErrNameAlreadyExist)
	}
	if err == nil && existing.Kind == nodes.NodeKindFile {
		locked, lockErr := e.files.NodeHasActiveLock(c.Context(), existing.ID)
		if lockErr != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCreateFileUpload)
		}
		if locked {
			return api.Error(c, fiber.StatusConflict, ErrFileLocked)
		}
	}
	sessionID := e.id.Generate().Int64()
	key := blobKey(uid, e.id.Generate().Int64())
	expires := time.Now().Add(30 * time.Minute) // TODO: make configurable

	url, headers, err := e.storage.PresignPut(c.Context(), key, mimeType, param.SHA256, param.SizeBytes)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCreatePresignedURL)
	}

	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		fdb := e.files.WithTx(tx)

		if err := fdb.EnsureStorageUsage(c.Context(), parent.OwnerID); err != nil {
			return err
		}

		n, err := fdb.ReserveSpace(c.Context(), files.ReserveSpaceParams{
			Size:    param.SizeBytes,
			OwnerID: parent.OwnerID,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.New(ErrQuotaExceeded)
		}

		_, err = fdb.CreateUploadSession(c.Context(), files.CreateUploadSessionParams{
			ID:                  sessionID,
			OwnerID:             parent.OwnerID,
			CreatedBy:           uid,
			ParentID:            param.ParentID,
			Name:                name,
			MimeType:            mimeType,
			Overwrite:           param.Overwrite,
			S3Key:               key,
			ReservedBytes:       param.SizeBytes,
			ExpiresAt:           ts(expires),
			IndexForSearch:      indexForSearch,
			GenerateDescription: param.GenerateDescription,
		})
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		slog.Error("unable to create file upload", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCreateFileUpload)
	}
	return c.JSON(StartUploadResponse{
		UploadID:  sessionID,
		Method:    fiber.MethodPut,
		URL:       url,
		Headers:   headers,
		ExpiresAt: expires,
	})
}

// CompleteUpload
// @ID completeUpload
// @Summary      Complete an upload
// @Description  Verifies the uploaded object and creates the file (or a new version when overwrite was requested). Safe to call again: a completed upload returns the same file.
// @Tags         files
// @Produce      json
// @Param        id   path      string  true  "Upload id"
// @Success      200  {object}  FileItem
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      410  {object}  api.ApiErrorResponse
// @Failure      422  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /files/uploads/{id}/complete [post]
func (e *Entity) CompleteUpload(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	id, err := idParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}

	sess, err := e.loadSession(c.Context(), uid, id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetUploadSession)
	}

	switch sess.Status {
	case files.UploadStatusCompleted:
		n, err := e.completedNode(c.Context(), sess)
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetCompleteNode)
		}
		return c.JSON(n)
	case files.UploadStatusActive:
	default:
		return api.Error(c, fiber.StatusBadRequest, ErrUploadClosed)
	}
	if time.Now().After(sess.ExpiresAt.Time) {
		return api.Error(c, fiber.StatusBadRequest, ErrUploadIsExpired)
	}
	ok, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{
		NodeID: sess.ParentID,
		UserID: uid,
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !ok {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}

	obj, err := e.storage.Head(c.Context(), sess.S3Key)
	if err != nil {
		if errors.Is(err, errObjectNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrUploadIncomplete)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckObjectHead)
	}

	if obj.Size != sess.ReservedBytes {
		if err := e.closeSession(c.Context(), id, files.UploadStatusFailed); err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCloseUploadSession)
		}
		return api.Error(c, fiber.StatusForbidden, ErrSizeMismatch)
	}

	versioning := true
	if e.admin != nil {
		if loaded, settingsErr := e.admin.GetSettings(c.Context()); settingsErr == nil {
			versioning = loaded.Storage.Versioning
		}
	}
	var node nodes.Node
	var searchEventID, ingestEventID int64
	var replacedKeys []string
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		n, searchID, ingestID, oldKeys, err := e.commit(c.Context(), e.files.WithTx(tx), e.nodes.WithTx(tx), sess, uid, obj.Size, versioning)
		if err != nil {
			return err
		}
		node = n
		searchEventID = searchID
		ingestEventID = ingestID
		replacedKeys = oldKeys
		return nil
	})
	if err != nil {
		if errors.Is(err, errorFileLocked) {
			return api.Error(c, fiber.StatusConflict, ErrFileLocked)
		}
		return api.Error(c, fiber.StatusForbidden, err.Error())
	}
	for _, key := range replacedKeys {
		if key == "" {
			continue
		}
		if err := e.storage.Delete(c.Context(), key); err != nil {
			slog.Warn("unable to delete replaced file version object", slog.String("key", key), slog.String("error", err.Error()))
		}
	}
	if e.queue != nil && searchEventID != 0 {
		if err := e.queue.Enqueue(c.Context(), strconv.FormatInt(searchEventID, 10)); err != nil {
			slog.Warn("unable to enqueue search index task", slog.Int64("event_id", searchEventID), slog.String("error", err.Error()))
		}
	}
	if e.ingestQueue != nil && ingestEventID != 0 {
		if err := e.ingestQueue.Enqueue(c.Context(), strconv.FormatInt(ingestEventID, 10)); err != nil {
			slog.Warn("unable to enqueue ingestion task", slog.Int64("event_id", ingestEventID), slog.String("error", err.Error()))
		}
	}
	indexStatus, err := e.files.GetNodeIndexStatus(c.Context(), node.ID)
	if err != nil {
		slog.Warn("unable to load file index status", slog.Int64("node_id", node.ID), slog.String("error", err.Error()))
	}
	item := toFileItem(node, indexStatus)
	if e.notifier != nil {
		body := "Uploaded to My files"
		if sess.ParentID != 0 {
			if parent, err := e.nodes.GetNode(c.Context(), sess.ParentID); err == nil && strings.TrimSpace(parent.Name) != "" {
				body = "Uploaded to " + parent.Name
			}
		}
		if _, _, err := e.notifier.Create(c.Context(), notifications.Input{
			UserID:   uid,
			Type:     "file_uploaded",
			Category: "uploads",
			Title:    "Uploaded " + node.Name,
			Body:     body,
			Data:     notifications.TargetData("file", node.ID, nil),
		}); err != nil {
			slog.Warn("unable to create upload notification", slog.Int64("file_id", node.ID), slog.String("error", err.Error()))
		}
		e.checkStorageAlert(c.Context(), node.OwnerID)
	}
	return c.JSON(item)
}

func (e *Entity) checkStorageAlert(ctx context.Context, ownerID int64) {
	if e.notifier == nil || ownerID == 0 {
		return
	}
	usage, err := storageusage.New(e.pool).GetUserStorageUsage(ctx, ownerID)
	if err != nil {
		return
	}
	quota := int64(0)
	if usage.QuotaBytes != nil && *usage.QuotaBytes > 0 {
		quota = *usage.QuotaBytes
	} else if e.admin != nil {
		if settings, err := e.admin.GetSettings(ctx); err == nil {
			quota = settings.Storage.DefaultQuotaBytes
		}
	}
	if quota <= 0 || usage.UsedBytes+usage.ReservedBytes <= quota*9/10 {
		return
	}
	_, _, err = e.notifier.Create(ctx, notifications.Input{
		UserID:   ownerID,
		Type:     "storage_almost_full",
		Category: "storage",
		Title:    "Storage almost full",
		Body:     "You have used over 90% of your storage.",
		Dedupe:   fmt.Sprintf("storage_alert:%d", ownerID),
		Data:     notifications.TargetData("storage", ownerID, nil),
	})
	if err != nil {
		slog.Warn("unable to create storage notification", slog.Int64("user_id", ownerID), slog.String("error", err.Error()))
	}
}

// AbortUpload
// @ID abortUpload
// @Summary      Abort an upload
// @Description  Releases the reserved space and deletes the uploaded object, if any.
// @Tags         uploads
// @Param        id   path  string  true  "Upload id"
// @Success      204
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /files/uploads/{id} [delete]
func (e *Entity) AbortUpload(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	id, err := idParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}

	sess, err := e.loadSession(c.Context(), uid, id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetUploadSession)
	}

	err = e.closeSession(c.Context(), sess.ID, files.UploadStatusFailed)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCloseUploadSession)
	}
	return c.SendStatus(fiber.StatusOK)
}

// Download
// @ID downloadFile
// @Summary      Get a download URL
// @Description  Returns a short-lived presigned URL for the current version of a file.
// @Tags         files
// @Produce      json
// @Param        id      path      string  true   "File id"
// @Param        inline  query     bool    false  "Open in the browser instead of downloading"  default(false)
// @Success      200     {object}  DownloadResponse
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /files/nodes/{id}/download [get]
func (e *Entity) Download(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	id, err := idParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}

	ok, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{
		NodeID: id,
		UserID: uid,
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !ok {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}

	b, err := e.files.GetNodeBlob(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNodeBlob)
	}

	url, expiresAt, err := storagepkg.PresignGetCached(c.Context(), e.cache, e.storage, b.S3Key, b.MimeType, fiber.Query[bool](c, "inline", false))
	if err != nil {
		return api.Error(c, fiber.StatusInsufficientStorage, ErrUnableToGetObjectPresignedURL)
	}
	return c.JSON(DownloadResponse{
		URL:       url,
		ExpiresAt: expiresAt,
	})
}

type adminSettings struct {
	AIEnabled      bool
	AutoIndex      bool
	MaxUploadBytes int64
	Versioning     bool
}
