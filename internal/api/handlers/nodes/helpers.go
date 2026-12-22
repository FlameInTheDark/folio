package nodes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type FileCursor struct {
	Name string `json:"n"`
	ID   int64  `json:"i"`
}

func (c FileCursor) Encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func DecodeFileCursor(s string) (*FileCursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	var c FileCursor
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.ID < 0 {
		return nil, errors.New("invalid cursor")
	}
	return &c, nil
}

func pageParams(c fiber.Ctx) (*FileCursor, int32, error) {
	raw := c.Query("cursor")
	if len(raw) > 512 {
		return nil, 0, api.Error(c, fiber.StatusBadRequest, ErrInvalidCursor)
	}
	cur, err := DecodeFileCursor(raw)
	if err != nil {
		return nil, 0, api.Error(c, fiber.StatusBadRequest, ErrInvalidCursor)
	}
	limit := min(max(fiber.Query[int](c, "limit", 50), 1), 200)
	return cur, int32(limit), nil
}

func nodeID(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, fiber.NewError(fiber.StatusBadRequest, "invalid node id")
	}
	return id, nil
}

func cleanNodeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 255 || name == "." || name == ".." || !utf8.ValidString(name) {
		return "", errors.New(ErrInvalidName)
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return "", errors.New(ErrInvalidName)
	}
	return name, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func parseNodeIDs(ids []string) ([]int64, error) {
	if len(ids) > 200 {
		return nil, errors.New(ErrBadRequest)
	}
	result := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, raw := range ids {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New(ErrInvalidNodeID)
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result, nil
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func paginate(files []FileItem, limit int32) ([]FileItem, string) {
	if int32(len(files)) <= limit {
		return files, ""
	}
	files = files[:limit]
	last := files[len(files)-1]
	return files, FileCursor{Name: last.Name, ID: last.ID}.Encode()
}

func (e *Entity) requireRead(ctx context.Context, userID, nodeID int64) error {
	ok, err := e.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: nodeID, UserID: userID})
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("not allowed")
	}
	return nil
}
