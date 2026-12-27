package files

import (
	"errors"

	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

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
