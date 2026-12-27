package files

import (
	"log/slog"
	"strings"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/FlameInTheDark/folio/internal/notifications"
	storagepkg "github.com/FlameInTheDark/folio/internal/storage"
	"github.com/gofiber/fiber/v3"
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

	result, err := e.drive.StartUpload(c.Context(), drive.UploadStartInput{
		UserID:              uid,
		ParentID:            param.ParentID,
		Name:                name,
		MimeType:            param.MimeType,
		SizeBytes:           param.SizeBytes,
		SHA256:              param.SHA256,
		Overwrite:           param.Overwrite,
		IndexForSearch:      param.IndexForSearch,
		GenerateDescription: param.GenerateDescription,
	})
	if err != nil {
		return writeDriveError(c, err)
	}
	return c.JSON(StartUploadResponse{
		UploadID:  result.UploadID,
		Method:    fiber.MethodPut,
		URL:       result.URL,
		Headers:   result.Headers,
		ExpiresAt: result.ExpiresAt,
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

	result, err := e.drive.CompleteUpload(c.Context(), uid, id)
	if err != nil {
		return writeDriveError(c, err)
	}
	item := toFileItem(result.Node, result.IndexStatus)
	if !result.AlreadyCompleted && e.notifier != nil {
		body := "Uploaded to My files"
		if result.ParentID != 0 {
			if parent, err := e.nodes.GetNode(c.Context(), result.ParentID); err == nil && strings.TrimSpace(parent.Name) != "" {
				body = "Uploaded to " + parent.Name
			}
		}
		if _, _, err := e.notifier.Create(c.Context(), notifications.Input{
			UserID:   uid,
			Type:     "file_uploaded",
			Category: "uploads",
			Title:    "Uploaded " + result.Node.Name,
			Body:     body,
			Data:     notifications.TargetData("file", result.Node.ID, nil),
		}); err != nil {
			slog.Warn("unable to create upload notification", slog.Int64("file_id", result.Node.ID), slog.String("error", err.Error()))
		}
		e.checkStorageAlert(c.Context(), result.Node.OwnerID)
	}
	return c.JSON(item)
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

	if err := e.drive.AbortUpload(c.Context(), uid, id); err != nil {
		return writeDriveError(c, err)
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
