package files

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/FlameInTheDark/folio/internal/filetemplates"
	"github.com/FlameInTheDark/folio/internal/metadata"
	"github.com/FlameInTheDark/folio/internal/search"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// CreateFile creates a new empty text or office document
// @ID createFile
// @Summary      Create file
// @Description  Creates an empty text or office document in an accessible folder. Text files keep the provided name and extension. Office documents append the selected format extension when missing.
// @Tags         files
// @Accept       json
// @Produce      json
// @Param        request body CreateFileRequest true "File details"
// @Success      201 {object} FileItem
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      409 {object} api.ApiErrorResponse
// @Failure      413 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /files/nodes [post]
func (e *Entity) CreateFile(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	param := new(CreateFileRequest)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if param.ParentID <= 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}
	name, err := cleanName(param.Name)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrIncorrectName)
	}
	format := strings.ToLower(strings.TrimSpace(param.Format))
	if !filetemplates.IsTextFormat(format) && !filetemplates.IsOfficeFormat(format) {
		return api.Error(c, fiber.StatusBadRequest, ErrUnsupportedFormat)
	}
	if filetemplates.IsTextFormat(format) {
		if strings.TrimSpace(strings.TrimPrefix(filepath.Ext(name), ".")) == "" {
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidExtension)
		}
	} else {
		suffix := "." + format
		if !strings.HasSuffix(strings.ToLower(name), suffix) {
			name += suffix
		}
		name, err = cleanName(name)
		if err != nil {
			return api.Error(c, fiber.StatusBadRequest, ErrIncorrectName)
		}
	}

	data, templateMIME, err := filetemplates.Render(format)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrUnsupportedFormat)
	}
	mimeType := templateMIME
	if filetemplates.IsTextFormat(format) {
		mimeType = textFileMIME(name)
	}
	mimeType = drive.NormalizeMime(mimeType, name)

	ok, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: param.ParentID, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !ok {
		return api.Error(c, fiber.StatusForbidden, ErrWriteNotAllowed)
	}
	parent, err := e.nodes.GetNode(c.Context(), param.ParentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
	}
	if parent.DeletedAt.Valid {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	if parent.Kind == nodes.NodeKindFile {
		return api.Error(c, fiber.StatusBadRequest, ErrNotAFolder)
	}
	if e.admin != nil {
		if settings, settingsErr := e.admin.GetSettings(c.Context()); settingsErr == nil && settings.Storage.MaxUploadBytes > 0 && int64(len(data)) > settings.Storage.MaxUploadBytes {
			return api.Error(c, fiber.StatusRequestEntityTooLarge, ErrTooLarge)
		}
	}
	pol, err := e.policyFor(c.Context(), e.files, param.ParentID)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetPolicy)
	}
	if err := allowPolicy(pol, int64(len(data)), mimeType); err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	if _, err := e.nodes.GetChildByName(c.Context(), nodes.GetChildByNameParams{ParentID: param.ParentID, Name: name}); err == nil {
		return api.Error(c, fiber.StatusConflict, ErrNameAlreadyExists)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetChildByName)
	}

	nodeID := e.id.Generate().Int64()
	blobID := e.id.Generate().Int64()
	versionID := e.id.Generate().Int64()
	key := drive.BlobKey(parent.OwnerID, blobID)
	if err := e.storage.Put(c.Context(), key, bytes.NewReader(data)); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetObjectPresignedURL)
	}

	var node nodes.Node
	var searchEventID int64
	var metadataEventID int64
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		fq := e.files.WithTx(tx)
		nq := e.nodes.WithTx(tx)
		if _, err := fq.CreateBlob(c.Context(), files.CreateBlobParams{
			ID: blobID, OwnerID: parent.OwnerID, S3Key: key, SizeBytes: int64(len(data)), MimeType: mimeType,
		}); err != nil {
			return err
		}
		created, err := nq.CreateFileNode(c.Context(), nodes.CreateFileNodeParams{
			ID: nodeID, ParentID: param.ParentID, Name: name, VersionID: versionID,
			SizeBytes: int64(len(data)), MimeType: mimeType,
		})
		if err != nil {
			return err
		}
		if _, err := fq.CreateFileVersion(c.Context(), files.CreateFileVersionParams{
			ID: versionID, NodeID: created.ID, BlobID: blobID, VersionNo: 1,
			IndexStatus: files.IndexStatusSkipped, CreatedBy: uid,
		}); err != nil {
			return err
		}
		if err := fq.EnsureStorageUsage(c.Context(), parent.OwnerID); err != nil {
			return err
		}
		adjusted, err := fq.AdjustStorageUsage(c.Context(), files.AdjustStorageUsageParams{OwnerID: parent.OwnerID, Delta: int64(len(data))})
		if err != nil {
			return err
		}
		if adjusted == 0 {
			return errors.New(ErrQuotaExceeded)
		}
		searchEventID = e.id.Generate().Int64()
		payload, _ := json.Marshal(map[string]int64{"node_id": created.ID, "version_id": versionID, "owner_id": parent.OwnerID})
		if err := fq.InsertOutbox(c.Context(), files.InsertOutboxParams{
			ID: searchEventID, EventType: search.EventFileIndex, AggregateID: created.ID, Payload: payload,
		}); err != nil {
			return err
		}
		metadataEventID, err = metadata.QueueVersion(c.Context(), fq, e.id, created.ID, versionID, parent.OwnerID, "create")
		if err != nil {
			return err
		}
		node = created
		return nil
	})
	if err != nil {
		_ = e.storage.Delete(context.Background(), key)
		if pgconv.IsUniqueViolation(err) {
			return api.Error(c, fiber.StatusConflict, ErrNameAlreadyExists)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		if err.Error() == ErrQuotaExceeded {
			return api.Error(c, fiber.StatusRequestEntityTooLarge, ErrQuotaExceeded)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCreateFileUpload)
	}
	if e.queue != nil && searchEventID != 0 {
		_ = e.queue.Enqueue(c.Context(), strconv.FormatInt(searchEventID, 10))
	}
	if e.metadataQueue != nil && metadataEventID != 0 {
		_ = e.metadataQueue.Enqueue(c.Context(), strconv.FormatInt(metadataEventID, 10))
	}
	return c.Status(fiber.StatusCreated).JSON(toFileItem(node, string(files.IndexStatusSkipped)))
}
