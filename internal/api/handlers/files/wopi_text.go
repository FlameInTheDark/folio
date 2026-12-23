package files

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/search"
	wopisvc "github.com/FlameInTheDark/folio/internal/wopi"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// EditorCapabilities returns whether the office editor and which extensions are available
// @ID getEditorCapabilities
// @Summary      Get document editor capabilities
// @Description  Reports whether the WOPI office editor is configured and which extensions can be opened.
// @Tags         editor
// @Produce      json
// @Success      200 {object} EditorCapabilities
// @Failure      401 {object} api.ApiErrorResponse
// @Router       /files/editor/capabilities [get]
func (e *Entity) EditorCapabilities(c fiber.Ctx) error {
	enabled := e.wopi != nil && e.wopi.Enabled()
	resp := EditorCapabilities{Enabled: enabled, Extensions: []string{}}
	if enabled {
		resp.Extensions = wopisvc.SupportedExtensions()
		resp.EditorOrigin = e.wopi.EditorOrigin()
	}
	return c.JSON(resp)
}

// OpenWopi returns a WOPI editor action URL and access token
// @ID openWopi
// @Summary      Open a document in the office editor
// @Description  Creates a short-lived WOPI access token bound to the current user, file, and mode and returns the editor action URL.
// @Tags         editor
// @Accept       json
// @Produce      json
// @Param        id      path string            true "File id"
// @Param        request body RequestOpenWopi   true "Editor mode"
// @Success      200 {object} WopiOpenResponse
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /files/nodes/{id}/wopi/open [post]
func (e *Entity) OpenWopi(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	if e.wopi == nil || !e.wopi.Enabled() {
		return api.Error(c, fiber.StatusNotFound, ErrWopiUnavailable)
	}
	id, err := idParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}
	param := new(RequestOpenWopi)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	mode := strings.ToLower(strings.TrimSpace(param.Mode))
	if mode != "view" && mode != "edit" {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
	}
	if node.DeletedAt.Valid || node.Kind != nodes.NodeKindFile {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	ext := search.Extension(node.Name)
	if !wopisvc.IsSupportedExtension(ext) {
		return api.Error(c, fiber.StatusBadRequest, ErrWopiUnsupported)
	}
	allowed, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !allowed {
		return api.Error(c, fiber.StatusForbidden, ErrAccessDenied)
	}
	if mode == "edit" {
		allowed, err = e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: id, UserID: uid})
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
		}
		if !allowed {
			return api.Error(c, fiber.StatusForbidden, ErrAccessDenied)
		}
	}
	actionURL, err := e.wopi.OpenTarget(c.Context(), ext, mode, id)
	if err != nil {
		return api.Error(c, fiber.StatusServiceUnavailable, ErrWopiUnavailable)
	}
	token, ttl, err := e.wopi.GenerateToken(uid, id, mode)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrWopiUnavailable)
	}
	return c.JSON(WopiOpenResponse{
		URL: actionURL, AccessToken: token, AccessTokenTTL: ttl,
		EditorOrigin: e.wopi.EditorOrigin(), Mode: mode, NodeID: id,
	})
}

func isEditableTextFile(mimeType, name string) bool {
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	if index := strings.IndexByte(mimeType, ';'); index >= 0 {
		mimeType = strings.TrimSpace(mimeType[:index])
	}
	if strings.HasPrefix(mimeType, "text/") || mimeType == "application/json" ||
		mimeType == "application/xml" || mimeType == "application/yaml" || mimeType == "application/x-yaml" {
		return true
	}
	ext := search.Extension(name)
	switch ext {
	case "txt", "md", "markdown", "csv", "tsv", "json", "log", "yaml", "yml", "xml", "html", "htm",
		"css", "js", "ts", "tsx", "jsx", "go", "py", "rs", "java", "sql", "toml", "ini", "conf":
		return true
	}
	return false
}

func (e *Entity) loadTextFile(c fiber.Ctx) (nodes.Node, []byte, error) {
	uid := auth.UserIDFrom(c)
	id, err := idParam(c)
	if err != nil {
		return nodes.Node{}, nil, errors.New(ErrInvalidID)
	}
	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, nil, errors.New(ErrNotFound)
		}
		return nodes.Node{}, nil, err
	}
	if node.DeletedAt.Valid || node.Kind != nodes.NodeKindFile {
		return nodes.Node{}, nil, errors.New(ErrNotFound)
	}
	ok, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: id, UserID: uid})
	if err != nil || !ok {
		return nodes.Node{}, nil, errors.New(ErrAccessDenied)
	}
	mimeType := ""
	if node.MimeType != nil {
		mimeType = *node.MimeType
	}
	if !isEditableTextFile(mimeType, node.Name) {
		return nodes.Node{}, nil, errors.New(ErrTextFileRequired)
	}
	blob, err := e.files.GetNodeBlob(c.Context(), id)
	if err != nil {
		return nodes.Node{}, nil, err
	}
	data, err := e.storage.Get(c.Context(), blob.S3Key)
	if err != nil {
		return nodes.Node{}, nil, err
	}
	return node, data, nil
}

// GetTextFile returns editable text content for a text file
// @ID getTextFile
// @Summary      Get text file contents
// @Description  Returns the current text content and version for a readable text-like file.
// @Tags         files
// @Produce      json
// @Param        id path string true "File id"
// @Success      200 {object} TextFileResponse
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /files/nodes/{id}/text [get]
func (e *Entity) GetTextFile(c fiber.Ctx) error {
	node, data, err := e.loadTextFile(c)
	if err != nil {
		switch err.Error() {
		case ErrInvalidID, ErrTextFileRequired:
			return api.Error(c, fiber.StatusBadRequest, err.Error())
		case ErrNotFound:
			return api.Error(c, fiber.StatusNotFound, err.Error())
		case ErrAccessDenied:
			return api.Error(c, fiber.StatusForbidden, err.Error())
		default:
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNodeBlob)
		}
	}
	version := ""
	if node.CurrentVersionID != nil {
		version = strconv.FormatInt(*node.CurrentVersionID, 10)
	}
	return c.JSON(TextFileResponse{Name: node.Name, Content: string(data), Version: version})
}

// SaveTextFile saves editable text content as a new file version
// @ID saveTextFile
// @Summary      Save text file contents
// @Description  Saves new content for a text-like file as a new version with optimistic concurrency checking.
// @Tags         files
// @Accept       json
// @Produce      json
// @Param        id      path string                true "File id"
// @Param        request body RequestSaveTextFile   true "New text content"
// @Success      200 {object} TextFileResponse
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      409 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /files/nodes/{id}/text [put]
func (e *Entity) SaveTextFile(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := idParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}
	param := new(RequestSaveTextFile)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if !utf8.ValidString(param.Content) {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
	}
	if node.DeletedAt.Valid || node.Kind != nodes.NodeKindFile {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	mimeType := ""
	if node.MimeType != nil {
		mimeType = *node.MimeType
	}
	if !isEditableTextFile(mimeType, node.Name) {
		return api.Error(c, fiber.StatusBadRequest, ErrTextFileRequired)
	}
	allowed, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !allowed {
		return api.Error(c, fiber.StatusForbidden, ErrAccessDenied)
	}
	locked, err := e.files.NodeHasActiveLock(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
	}
	if locked {
		return api.Error(c, fiber.StatusConflict, ErrFileLocked)
	}
	maxBytes := int64(500_000_000)
	if e.admin != nil {
		if settings, err := e.admin.GetSettings(c.Context()); err == nil && settings.Storage.MaxUploadBytes > 0 {
			maxBytes = settings.Storage.MaxUploadBytes
		}
	}
	data := []byte(param.Content)
	if int64(len(data)) > maxBytes {
		return api.Error(c, fiber.StatusRequestEntityTooLarge, ErrTooLarge)
	}
	currentVersion := ""
	if node.CurrentVersionID != nil {
		currentVersion = strconv.FormatInt(*node.CurrentVersionID, 10)
	}
	if strings.TrimSpace(param.Version) != "" && param.Version != currentVersion {
		return api.Error(c, fiber.StatusConflict, ErrVersionConflict)
	}
	reingest := false
	if node.ParentID != nil {
		reingest = e.autoReingestOnUpdate(c.Context(), e.files, node.OwnerID, *node.ParentID)
	}
	indexStatus := files.IndexStatusSkipped
	if reingest {
		indexStatus = files.IndexStatusPending
	}
	blobID := e.id.Generate().Int64()
	newVersionID := e.id.Generate().Int64()
	key := blobKey(node.OwnerID, blobID)
	if err := e.storage.Put(c.Context(), key, bytes.NewReader(data)); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetObjectPresignedURL)
	}
	var oldKeys []string
	var indexEventID, ingestEventID int64
	versioning := true
	if e.admin != nil {
		if settings, err := e.admin.GetSettings(c.Context()); err == nil {
			versioning = settings.Storage.Versioning
		}
	}
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		nq := e.nodes.WithTx(tx)
		lockedNode, err := nq.GetNodeForUpdate(c.Context(), id)
		if err != nil {
			return err
		}
		lockedVersion := ""
		if lockedNode.CurrentVersionID != nil {
			lockedVersion = strconv.FormatInt(*lockedNode.CurrentVersionID, 10)
		}
		if lockedVersion != currentVersion {
			return errors.New(ErrVersionConflict)
		}
		fq := e.files.WithTx(tx)
		lockedNow, err := fq.NodeHasActiveLock(c.Context(), id)
		if err != nil {
			return err
		}
		if lockedNow {
			return errors.New(ErrFileLocked)
		}
		if _, err := fq.CreateBlob(c.Context(), files.CreateBlobParams{
			ID: blobID, OwnerID: node.OwnerID, S3Key: key, SizeBytes: int64(len(data)), MimeType: normalizeMime(mimeType, node.Name),
		}); err != nil {
			return err
		}
		versionNo, err := fq.NextVersionNo(c.Context(), id)
		if err != nil {
			return err
		}
		if err := fq.CarryNodeIndexedAt(c.Context(), id); err != nil {
			return err
		}
		if _, err := fq.CreateFileVersion(c.Context(), files.CreateFileVersionParams{
			ID: newVersionID, NodeID: id, BlobID: blobID, VersionNo: versionNo,
			IndexStatus: indexStatus, CreatedBy: uid,
		}); err != nil {
			return err
		}
		if err := nq.SetCurrentVersion(c.Context(), nodes.SetCurrentVersionParams{NodeID: id, VersionID: newVersionID}); err != nil {
			return err
		}
		if err := fq.EnsureStorageUsage(c.Context(), node.OwnerID); err != nil {
			return err
		}
		adjusted, err := fq.AdjustStorageUsage(c.Context(), files.AdjustStorageUsageParams{OwnerID: node.OwnerID, Delta: int64(len(data))})
		if err != nil {
			return err
		}
		if adjusted == 0 {
			return errors.New(ErrQuotaExceeded)
		}
		if !versioning {
			oldBlobs, err := fq.DeleteOldFileVersions(c.Context(), files.DeleteOldFileVersionsParams{NodeID: id, KeepVersionID: newVersionID})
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
				if err := fq.DecrementStorageUsageByOwner(c.Context(), files.DecrementStorageUsageByOwnerParams{OwnerID: node.OwnerID, Amount: oldSize}); err != nil {
					return err
				}
			}
		}
		indexEventID = e.id.Generate().Int64()
		payload, _ := json.Marshal(map[string]any{"node_id": id, "owner_id": node.OwnerID, "version_id": newVersionID})
		if err := fq.InsertOutbox(c.Context(), files.InsertOutboxParams{ID: indexEventID, EventType: search.EventFileIndex, AggregateID: id, Payload: payload}); err != nil {
			return err
		}
		if reingest {
			ingestEventID = e.id.Generate().Int64()
			if err := fq.InsertOutbox(c.Context(), files.InsertOutboxParams{ID: ingestEventID, EventType: "file_ingest", AggregateID: id, Payload: payload}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		_ = e.storage.Delete(context.Background(), key)
		if err.Error() == ErrVersionConflict {
			return api.Error(c, fiber.StatusConflict, ErrVersionConflict)
		}
		if err.Error() == ErrFileLocked {
			return api.Error(c, fiber.StatusConflict, ErrFileLocked)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetParentNode)
	}
	for _, oldKey := range oldKeys {
		_ = e.storage.Delete(context.Background(), oldKey)
	}
	if e.queue != nil && indexEventID != 0 {
		_ = e.queue.Enqueue(c.Context(), strconv.FormatInt(indexEventID, 10))
	}
	if e.ingestQueue != nil && ingestEventID != 0 {
		_ = e.ingestQueue.Enqueue(c.Context(), strconv.FormatInt(ingestEventID, 10))
	}
	resp := TextFileResponse{
		Name:        node.Name,
		Content:     param.Content,
		Version:     strconv.FormatInt(newVersionID, 10),
		IndexStatus: string(indexStatus),
	}
	if saved, err := e.nodes.GetNode(c.Context(), id); err == nil {
		resp.Name = saved.Name
		modified := saved.ModifiedAt.Time
		resp.ModifiedAt = &modified
		if saved.IndexedAt.Valid {
			indexedAt := saved.IndexedAt.Time
			resp.IndexedAt = &indexedAt
		}
	}
	return c.JSON(resp)
}
