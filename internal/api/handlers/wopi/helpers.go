package wopi

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/nodelocks"
	wopisvc "github.com/FlameInTheDark/folio/internal/wopi"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type authInfo struct {
	claims wopisvc.Claims
	node   nodes.Node
}

func (e *Entity) authenticate(c fiber.Ctx, nodeID int64, write bool) (authInfo, int, string) {
	if e.service == nil || !e.service.Enabled() {
		return authInfo{}, fiber.StatusNotFound, ErrEditorDisabled
	}
	token := strings.TrimSpace(c.Query("access_token"))
	if token == "" {
		if bearer := c.Get(fiber.HeaderAuthorization); strings.HasPrefix(bearer, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(bearer, "Bearer "))
		}
	}
	claims, err := e.service.ValidateToken(token, nodeID)
	if err != nil {
		return authInfo{}, fiber.StatusUnauthorized, ErrInvalidAccessToken
	}
	node, err := e.nodes.GetNode(c.Context(), nodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return authInfo{}, fiber.StatusNotFound, ErrFileNotFound
		}
		return authInfo{}, fiber.StatusInternalServerError, ErrUnableToLoadFile
	}
	if node.DeletedAt.Valid || node.Kind != nodes.NodeKindFile {
		return authInfo{}, fiber.StatusNotFound, ErrFileNotFound
	}
	var disabled bool
	if err := e.pool.QueryRow(c.Context(), `SELECT disabled_at IS NOT NULL FROM users WHERE id = $1`, claims.UserID).Scan(&disabled); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return authInfo{}, fiber.StatusUnauthorized, ErrInvalidAccessToken
		}
		return authInfo{}, fiber.StatusInternalServerError, ErrUnableToLoadUser
	}
	if disabled {
		return authInfo{}, fiber.StatusForbidden, ErrUserDisabled
	}
	readAllowed, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: nodeID, UserID: claims.UserID})
	if err != nil {
		return authInfo{}, fiber.StatusInternalServerError, ErrUnableToCheckPermissions
	}
	if !readAllowed {
		return authInfo{}, fiber.StatusForbidden, ErrReadNotAllowed
	}
	if write {
		if claims.Mode != "edit" {
			return authInfo{}, fiber.StatusForbidden, ErrReadOnlyToken
		}
		writeAllowed, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{NodeID: nodeID, UserID: claims.UserID})
		if err != nil {
			return authInfo{}, fiber.StatusInternalServerError, ErrUnableToCheckPermissions
		}
		if !writeAllowed {
			return authInfo{}, fiber.StatusForbidden, ErrWriteNotAllowed
		}
	}
	return authInfo{claims: claims, node: node}, 0, ""
}

func (e *Entity) canWrite(ctx context.Context, nodeID, userID int64, claims wopisvc.Claims) bool {
	if claims.Mode != "edit" {
		return false
	}
	ok, err := e.nodes.CanWriteNode(ctx, nodes.CanWriteNodeParams{NodeID: nodeID, UserID: userID})
	return err == nil && ok
}

func versionString(node nodes.Node) string {
	if node.CurrentVersionID != nil {
		return strconv.FormatInt(*node.CurrentVersionID, 10)
	}
	return "0"
}

func parseNodeID(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New(ErrInvalidFileID)
	}
	return id, nil
}

func (e *Entity) maxFileBytes(ctx context.Context) int64 {
	if e.admin != nil {
		if settings, err := e.admin.GetSettings(ctx); err == nil && settings.Storage.MaxUploadBytes > 0 {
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
