package wopi

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/nodelocks"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

const lockDuration = 30 * time.Minute

func (e *Entity) CheckFileInfo(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(ErrInvalidFileID)
	}
	auth, status, message := e.authenticate(c, nodeID, false)
	if status != 0 {
		return c.Status(status).SendString(message)
	}
	blob, err := e.files.GetNodeBlob(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(ErrFileNotFound)
	}
	user, err := e.nodes.GetUserProfileByID(c.Context(), auth.claims.UserID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(ErrUnableToLoadUser)
	}
	modified := ""
	if auth.node.ModifiedAt.Valid {
		modified = auth.node.ModifiedAt.Time.UTC().Format(time.RFC3339)
	}
	return c.JSON(CheckFileInfoResponse{
		BaseFileName:            auth.node.Name,
		Size:                    blob.SizeBytes,
		OwnerID:                 strconv.FormatInt(auth.node.OwnerID, 10),
		UserID:                  strconv.FormatInt(auth.claims.UserID, 10),
		UserFriendlyName:        user.Name,
		UserCanWrite:            e.canWrite(c.Context(), nodeID, auth.claims.UserID, auth.claims),
		Version:                 versionString(auth.node),
		LastModifiedTime:        modified,
		PostMessageOrigin:       e.service.PublicOrigin(),
		SupportsLocks:           true,
		SupportsUpdate:          true,
		UserCanNotWriteRelative: true,
	})
}

func (e *Entity) GetFile(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(ErrInvalidFileID)
	}
	auth, status, message := e.authenticate(c, nodeID, false)
	if status != 0 {
		return c.Status(status).SendString(message)
	}
	blob, err := e.files.GetNodeBlob(c.Context(), nodeID)
	if err != nil {
		return c.Status(fiber.StatusNotFound).SendString(ErrFileNotFound)
	}
	data, err := e.storage.Get(c.Context(), blob.S3Key)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).SendString(ErrUnableToLoadFileContents)
	}
	mimeType := blob.MimeType
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	c.Set(fiber.HeaderContentType, mimeType)
	c.Set("X-WOPI-ItemVersion", versionString(auth.node))
	return c.Send(data)
}

func (e *Entity) CheckFile(c fiber.Ctx) error {
	nodeID, err := parseNodeID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(ErrInvalidFileID)
	}
	info, status, message := e.authenticate(c, nodeID, true)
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
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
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
				return errors.New(ErrLockIDRequired)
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
				e.id.Generate().Int64(), nodeID, info.node.OwnerID, info.claims.UserID, lockID, expires); err != nil {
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
			return errors.New(ErrUnsupportedLockOperation)
		}
	})
	if err != nil {
		return c.Status(fiber.StatusBadRequest).SendString(err.Error())
	}
	if conflict {
		return writeLockConflict(c, currentLock, ErrLockMismatch)
	}
	c.Set("X-WOPI-Lock", resultLock)
	return c.SendStatus(fiber.StatusOK)
}
