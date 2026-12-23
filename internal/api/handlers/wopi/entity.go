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
	"time"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/ingest"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/FlameInTheDark/folio/internal/queue"
	fs "github.com/FlameInTheDark/folio/internal/storage"
	wopisvc "github.com/FlameInTheDark/folio/internal/wopi"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const lockDuration = 30 * time.Minute

var (
	errTimestampConflict = errors.New("file was modified outside the editor")
	errQuotaExceeded     = errors.New("storage quota exceeded")
)

type lockConflictError struct {
	current string
}

func (e lockConflictError) Error() string { return "lock conflict" }

type Handler struct {
	pool        *pgxpool.Pool
	nodes       *nodes.Queries
	files       *dbfiles.Queries
	storage     fs.Storage
	admin       *adminservice.Service
	service     *wopisvc.Service
	id          *snowflake.Node
	queue       queue.Queue
	ingestQueue queue.Queue
}

func New(pool *pgxpool.Pool, store fs.Storage, service *wopisvc.Service, adminService *adminservice.Service, id *snowflake.Node, tasks, ingestTasks queue.Queue) *Handler {
	return &Handler{
		pool: pool, nodes: nodes.New(pool), files: dbfiles.New(pool), storage: store,
		admin: adminService, service: service, id: id, queue: tasks, ingestQueue: ingestTasks,
	}
}

func (h *Handler) Name() string { return "" }

func (h *Handler) Register(r fiber.Router) {
	if h.service == nil || !h.service.Enabled() {
		return
	}
	r.Get("/wopi/files/:id<int>", h.CheckFileInfo)
	r.Get("/wopi/files/:id<int>/contents", h.GetFile)
	r.Post("/wopi/files/:id<int>/contents", h.PutFile)
	r.Post("/wopi/files/:id<int>", h.CheckFile)
}

type authInfo struct {
	claims wopisvc.Claims
	node   nodes.Node
}

func (h *Handler) authenticate(c fiber.Ctx, nodeID int64, write bool) (authInfo, int, string) {
	if h.service == nil || !h.service.Enabled() {
		return authInfo{}, fiber.StatusNotFound, "office editor is disabled"
	}
	token := strings.TrimSpace(c.Query("access_token"))
	if token == "" {
		if bearer := c.Get(fiber.HeaderAuthorization); strings.HasPrefix(bearer, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(bearer, "Bearer "))
		}
	}
	claims, err := h.service.ValidateToken(token, nodeID)
	if err != nil {
		return authInfo{}, fiber.StatusUnauthorized, "invalid access token"
	}
	node, err := h.nodes.GetNode(c.Context(), nodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return authInfo{}, fiber.StatusNotFound, "file not found"
		}
		return authInfo{}, fiber.StatusInternalServerError, "unable to load file"
	}
	if node.DeletedAt.Valid || node.Kind != nodes.NodeKindFile {
		return authInfo{}, fiber.StatusNotFound, "file not found"
	}
	var disabled bool
	if err := h.pool.QueryRow(c.Context(), `SELECT disabled_at IS NOT NULL FROM users WHERE id = $1`, claims.UserID).Scan(&disabled); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return authInfo{}, fiber.StatusUnauthorized, "invalid access token"
		}
		return authInfo{}, fiber.StatusInternalServerError, "unable to load user"
	}
	if disabled {
		return authInfo{}, fiber.StatusForbidden, "user is disabled"
	}
	readAllowed, err := h.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: nodeID, UserID: claims.UserID})
	if err != nil {
		return authInfo{}, fiber.StatusInternalServerError, "unable to check permissions"
	}
	if !readAllowed {
		return authInfo{}, fiber.StatusForbidden, "read not allowed"
	}
	if write {
		if claims.Mode != "edit" {
			return authInfo{}, fiber.StatusForbidden, "read-only access token"
		}
		writeAllowed, err := h.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: nodeID, UserID: claims.UserID})
		if err != nil {
			return authInfo{}, fiber.StatusInternalServerError, "unable to check permissions"
		}
		if !writeAllowed {
			return authInfo{}, fiber.StatusForbidden, "write not allowed"
		}
	}
	return authInfo{claims: claims, node: node}, 0, ""
}

func (h *Handler) canWrite(ctx context.Context, nodeID, userID int64, claims wopisvc.Claims) bool {
	if claims.Mode != "edit" {
		return false
	}
	ok, err := h.nodes.CanWriteNode(ctx, nodes.CanWriteNodeParams{NodeID: nodeID, UserID: userID})
	return err == nil && ok
}

type checkFileInfoResponse struct {
	BaseFileName            string `json:"BaseFileName"`
	Size                    int64  `json:"Size"`
	OwnerID                 string `json:"OwnerId"`
	UserID                  string `json:"UserId"`
	UserFriendlyName        string `json:"UserFriendlyName"`
	UserCanWrite            bool   `json:"UserCanWrite"`
	Version                 string `json:"Version"`
	LastModifiedTime        string `json:"LastModifiedTime"`
	PostMessageOrigin       string `json:"PostMessageOrigin"`
	SupportsLocks           bool   `json:"SupportsLocks"`
	SupportsUpdate          bool   `json:"SupportsUpdate"`
	UserCanNotWriteRelative bool   `json:"UserCanNotWriteRelative"`
}

func versionString(node nodes.Node) string {
	if node.CurrentVersionID != nil {
		return strconv.FormatInt(*node.CurrentVersionID, 10)
	}
	return "0"
}

func (h *Handler) CheckFileInfo(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString("invalid file id")
	}
	auth, status, message := h.authenticate(c, nodeID, false)
	if status != 0 {
		return c.Status(status).SendString(message)
	}
	blob, err := h.files.GetNodeBlob(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("file not found")
	}
	user, err := h.nodes.GetUserProfileByID(c.Context(), auth.claims.UserID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("unable to load user")
	}
	modified := ""
	if auth.node.ModifiedAt.Valid {
		modified = auth.node.ModifiedAt.Time.UTC().Format(time.RFC3339)
	}
	return c.JSON(checkFileInfoResponse{
		BaseFileName:            auth.node.Name,
		Size:                    blob.SizeBytes,
		OwnerID:                 strconv.FormatInt(auth.node.OwnerID, 10),
		UserID:                  strconv.FormatInt(auth.claims.UserID, 10),
		UserFriendlyName:        user.Name,
		UserCanWrite:            h.canWrite(c.Context(), nodeID, auth.claims.UserID, auth.claims),
		Version:                 versionString(auth.node),
		LastModifiedTime:        modified,
		PostMessageOrigin:       h.service.PublicOrigin(),
		SupportsLocks:           true,
		SupportsUpdate:          true,
		UserCanNotWriteRelative: true,
	})
}

func (h *Handler) GetFile(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString("invalid file id")
	}
	auth, status, message := h.authenticate(c, nodeID, false)
	if status != 0 {
		return c.Status(status).SendString(message)
	}
	blob, err := h.files.GetNodeBlob(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("file not found")
	}
	data, err := h.storage.Get(c.Context(), blob.S3Key)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("unable to load file contents")
	}
	mimeType := blob.MimeType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	c.Set(fiber.HeaderContentType, mimeType)
	c.Set("X-WOPI-ItemVersion", versionString(auth.node))
	return c.Send(data)
}

func parseNodeID(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func (h *Handler) maxFileBytes(ctx context.Context) int64 {
	if h.admin != nil {
		if settings, err := h.admin.GetSettings(ctx); err == nil && settings.Storage.MaxUploadBytes > 0 {
			return settings.Storage.MaxUploadBytes
		}
	}
	return 500_000_000
}

func parseWopiTimestamp(raw string, modified pgtype.Timestamptz) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if !modified.Valid {
		return true
	}
	var parsed time.Time
	if unix, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if unix > 1_000_000_000_000 {
			parsed = time.UnixMilli(unix)
		} else {
			parsed = time.Unix(unix, 0)
		}
	} else {
		layouts := []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z", "2006-01-02T15:04:05Z"}
		for _, layout := range layouts {
			if value, err := time.Parse(layout, raw); err == nil {
				parsed = value
				break
			}
		}
	}
	if parsed.IsZero() {
		return true
	}
	return !parsed.UTC().Truncate(time.Second).Equal(modified.Time.UTC().Truncate(time.Second))
}

func activeLock(ctx context.Context, query nodelocks.Querier, nodeID int64, forUpdate bool) (nodelocks.Lock, bool, error) {
	return nodelocks.Effective(ctx, query, nodeID, forUpdate)
}

func writeLockConflict(c fiber.Ctx, current, reason string) error {
	c.Set("X-WOPI-Lock", current)
	if reason != "" {
		c.Set("X-WOPI-LockFailureReason", reason)
	}
	return c.Status(fiber.StatusConflict).SendString(reason)
}

func (h *Handler) PutFile(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString("invalid file id")
	}
	if !strings.EqualFold(strings.TrimSpace(c.Get("X-WOPI-Override")), "PUT") {
		return c.Status(fiber.StatusNotImplemented).SendString("unsupported WOPI operation")
	}
	auth, status, message := h.authenticate(c, nodeID, true)
	if status != 0 {
		return c.Status(status).SendString(message)
	}
	blob, err := h.files.GetNodeBlob(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("file not found")
	}
	ingestData, err := h.files.GetFileIngestData(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString("file not found")
	}
	originalVersion := int64(0)
	if auth.node.CurrentVersionID != nil {
		originalVersion = *auth.node.CurrentVersionID
	}
	if parseWopiTimestamp(c.Get("X-COOL-WOPI-Timestamp"), auth.node.ModifiedAt) {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"COOLStatusCode": 1010})
	}
	lockHeader := strings.TrimSpace(c.Get("X-WOPI-Lock"))
	currentLock, active, err := activeLock(c.Context(), h.pool, nodeID, false)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString("unable to check lock")
	}
	if active {
		if currentLock.Source != nodelocks.SourceWOPI || lockHeader == "" || lockHeader != currentLock.Token {
			return writeLockConflict(c, currentLock.Token, "lock mismatch")
		}
	} else if blob.SizeBytes > 0 {
		return writeLockConflict(c, "", "file must be locked before saving")
	}
	reingest := false
	if h.admin != nil && auth.node.ParentID != nil {
		if settings, settingsErr := h.admin.GetSettings(c.Context()); settingsErr == nil {
			if rows, policyErr := h.files.ListPolicyChain(c.Context(), *auth.node.ParentID); policyErr == nil {
				pol := ingest.ResolveFolderReingestPolicy(rows)
				userEnabled, _ := h.files.GetUserReingestOnUpdate(c.Context(), auth.node.OwnerID)
				reingest = ingest.AutoReingestEnabled(settings.AI.Enabled, settings.AI.ReingestOnUpdate, pol.Mode, pol.ReingestOnUpdate, userEnabled)
			}
		}
	}
	versionStatus := dbfiles.IndexStatusSkipped
	if reingest {
		versionStatus = dbfiles.IndexStatusPending
	}
	maxBytes := h.maxFileBytes(c.Context())
	if rawLen := strings.TrimSpace(c.Get(fiber.HeaderContentLength)); rawLen != "" {
		if parsedLen, err := strconv.ParseInt(rawLen, 10, 64); err == nil && parsedLen > maxBytes {
			return c.Status(fiber.StatusRequestEntityTooLarge).SendString("file is too large")
		}
	}

	blobID := h.id.Generate().Int64()
	newVersionID := h.id.Generate().Int64()
	newKey := fmt.Sprintf("blobs/%d/%d", auth.node.OwnerID, blobID)

	var reader io.Reader
	if stream := c.BodyStream(); stream != nil {
		reader = stream
	} else {
		reader = bytes.NewReader(c.Body())
	}
	counter := &countingReader{r: io.LimitReader(reader, maxBytes+1)}
	if err := h.storage.Put(c.Context(), newKey, counter); err != nil {
		_ = h.storage.Delete(context.Background(), newKey)
		slog.Warn("unable to store WOPI upload", slog.Int64("node_id", nodeID), slog.String("error", err.Error()))
		return c.Status(fiber.StatusInternalServerError).SendString("unable to store file")
	}
	if counter.n > maxBytes {
		_ = h.storage.Delete(context.Background(), newKey)
		return c.Status(fiber.StatusRequestEntityTooLarge).SendString("file is too large")
	}

	var oldKeys []string
	var indexEventID, ingestEventID int64
	mimeType := blob.MimeType
	if mimeType == "" {
		if auth.node.MimeType != nil {
			mimeType = *auth.node.MimeType
		}
	}
	versioning := true
	if h.admin != nil {
		if loaded, err := h.admin.GetSettings(c.Context()); err == nil {
			versioning = loaded.Storage.Versioning
		}
	}
	err = pgx.BeginFunc(c.Context(), h.pool, func(tx pgx.Tx) error {
		nq := h.nodes.WithTx(tx)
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
		fq := h.files.WithTx(tx)
		if _, err := fq.CreateBlob(c.Context(), dbfiles.CreateBlobParams{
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
		if _, err := fq.CreateFileVersion(c.Context(), dbfiles.CreateFileVersionParams{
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
		adjusted, err := fq.AdjustStorageUsage(c.Context(), dbfiles.AdjustStorageUsageParams{OwnerID: auth.node.OwnerID, Delta: counter.n})
		if err != nil {
			return err
		}
		if adjusted == 0 {
			return errQuotaExceeded
		}
		if !versioning {
			oldBlobs, err := fq.DeleteOldFileVersions(c.Context(), dbfiles.DeleteOldFileVersionsParams{NodeID: nodeID, KeepVersionID: newVersionID})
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
				if err := fq.DecrementStorageUsageByOwner(c.Context(), dbfiles.DecrementStorageUsageByOwnerParams{OwnerID: auth.node.OwnerID, Amount: oldSize}); err != nil {
					return err
				}
			}
		}
		indexEventID = h.id.Generate().Int64()
		payload, _ := json.Marshal(map[string]any{
			"node_id": nodeID, "owner_id": auth.node.OwnerID, "version_id": newVersionID,
		})
		if err := fq.InsertOutbox(c.Context(), dbfiles.InsertOutboxParams{
			ID: indexEventID, EventType: "file_index", AggregateID: nodeID, Payload: payload,
		}); err != nil {
			return err
		}
		if reingest {
			ingestEventID = h.id.Generate().Int64()
			if err := fq.InsertOutbox(c.Context(), dbfiles.InsertOutboxParams{
				ID: ingestEventID, EventType: "file_ingest", AggregateID: nodeID, Payload: payload,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		_ = h.storage.Delete(context.Background(), newKey)
		var lockErr lockConflictError
		switch {
		case errors.As(err, &lockErr):
			return writeLockConflict(c, lockErr.current, "lock mismatch")
		case errors.Is(err, errTimestampConflict):
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{"COOLStatusCode": 1010})
		case errors.Is(err, errQuotaExceeded):
			return c.Status(fiber.StatusRequestEntityTooLarge).SendString("storage quota exceeded")
		default:
			slog.Error("unable to commit WOPI save", slog.Int64("node_id", nodeID), slog.String("error", err.Error()))
			return c.Status(fiber.StatusInternalServerError).SendString("unable to save file")
		}
	}
	for _, key := range oldKeys {
		if key != "" {
			_ = h.storage.Delete(context.Background(), key)
		}
	}
	if h.queue != nil && indexEventID != 0 {
		if err := h.queue.Enqueue(c.Context(), strconv.FormatInt(indexEventID, 10)); err != nil {
			slog.Warn("unable to enqueue WOPI search event", slog.String("error", err.Error()))
		}
	}
	if h.ingestQueue != nil && ingestEventID != 0 {
		if err := h.ingestQueue.Enqueue(c.Context(), strconv.FormatInt(ingestEventID, 10)); err != nil {
			slog.Warn("unable to enqueue WOPI ingest event", slog.String("error", err.Error()))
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

func (h *Handler) CheckFile(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString("invalid file id")
	}
	info, status, message := h.authenticate(c, nodeID, true)
	if status != 0 {
		return c.Status(status).SendString(message)
	}
	override := strings.ToUpper(strings.TrimSpace(c.Get("X-WOPI-Override")))
	lockID := strings.TrimSpace(c.Get("X-WOPI-Lock"))
	oldLock := strings.TrimSpace(c.Get("X-WOPI-OldLock"))
	expires := time.Now().Add(lockDuration)

	var resultLock string
	var conflict bool
	var currentLock string
	err = pgx.BeginFunc(c.Context(), h.pool, func(tx pgx.Tx) error {
		current, active, err := activeLock(c.Context(), tx, nodeID, true)
		if err != nil {
			return err
		}
		if active {
			currentLock = current.Token
		}
		switch override {
		case "GET_LOCK":
			resultLock = ""
			if active {
				resultLock = current.Token
			}
			return nil
		case "LOCK":
			if lockID == "" {
				return errors.New("lock id is required")
			}
			if active {
				if current.Source != nodelocks.SourceWOPI || current.Token != lockID {
					// A WOPI client may replace its own lock using OldLock, but it
					// must never take over a lock created by WebDAV.
					if current.Source != nodelocks.SourceWOPI || oldLock == "" || current.Token != oldLock {
						conflict = true
						return nil
					}
				}
			}
			if _, err := tx.Exec(c.Context(), `DELETE FROM node_locks WHERE node_id = $1 AND source = 'wopi'`, nodeID); err != nil {
				return err
			}
			if _, err := tx.Exec(c.Context(), `INSERT INTO node_locks
				(id, node_id, owner_id, created_by, token, source, root_path, shared, recursive, owner_xml, expires_at, created_at)
				VALUES ($1, $2, $3, $4, $5, 'wopi', '', FALSE, FALSE, '', $6, now())`,
				h.id.Generate().Int64(), nodeID, info.node.OwnerID, info.claims.UserID, lockID, expires); err != nil {
				return err
			}
			resultLock = lockID
			return nil
		case "REFRESH_LOCK":
			if lockID == "" || !active || current.Source != nodelocks.SourceWOPI || current.Token != lockID {
				conflict = true
				return nil
			}
			if _, err := tx.Exec(c.Context(), `UPDATE node_locks SET expires_at = $2
				WHERE node_id = $1 AND source = 'wopi' AND token = $3`, nodeID, expires, lockID); err != nil {
				return err
			}
			resultLock = lockID
			return nil
		case "UNLOCK":
			if lockID == "" || !active || current.Source != nodelocks.SourceWOPI || current.Token != lockID {
				conflict = true
				return nil
			}
			if _, err := tx.Exec(c.Context(), `DELETE FROM node_locks
				WHERE node_id = $1 AND source = 'wopi' AND token = $2`, nodeID, lockID); err != nil {
				return err
			}
			resultLock = ""
			return nil
		default:
			return errors.New("unsupported lock operation")
		}
	})
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(err.Error())
	}
	if conflict {
		return writeLockConflict(c, currentLock, "lock mismatch")
	}
	c.Set("X-WOPI-Lock", resultLock)
	return c.SendStatus(fiber.StatusOK)
}
