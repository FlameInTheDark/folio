package nodes

import (
	"context"
	"errors"
	"strconv"

	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

func parentIDString(parentID *int64) string {
	if parentID == nil {
		return ""
	}
	return strconv.FormatInt(*parentID, 10)
}

func (e *Entity) detailsFromNode(ctx context.Context, q *nodes.Queries, userID int64, node nodes.Node) (NodeDetails, error) {
	owner, err := q.GetUserProfileByID(ctx, node.OwnerID)
	if err != nil {
		return NodeDetails{}, err
	}
	role := "owner"
	if node.OwnerID != userID {
		role, err = q.GetEffectiveShareRole(ctx, nodes.GetEffectiveShareRoleParams{
			NodeID: node.ID,
			UserID: userID,
		})
		if err != nil {
			return NodeDetails{}, err
		}
	}
	indexStatus := ""
	if node.Kind == nodes.NodeKindFile {
		statuses, err := q.GetNodeIndexStatusesByIDs(ctx, []int64{node.ID})
		if err != nil {
			return NodeDetails{}, err
		}
		if len(statuses) > 0 {
			indexStatus = statuses[0].IndexStatus
		}
	}
	details := NodeDetails{
		ID:          node.ID,
		Kind:        string(node.Kind),
		Name:        node.Name,
		SizeBytes:   valueOrZero(node.SizeBytes),
		MimeType:    valueOrEmpty(node.MimeType),
		IndexStatus: indexStatus,
		ModifiedAt:  node.ModifiedAt.Time,
		IndexedAt:   pgconv.TimePtr(node.IndexedAt),
		HasACL:      node.HasAcl,
		Icon:        node.Icon,
		Color:       node.Color,
		ParentID:    parentIDString(node.ParentID),
		OwnerID:     node.OwnerID,
		OwnerName:   owner.Name,
		OwnerEmail:  owner.Email,
		Role:        role,
	}
	return details, nil
}

func (e *Entity) readableNode(ctx context.Context, userID, nodeID int64) (nodes.Node, int, string) {
	node, err := e.nodes.GetNode(ctx, nodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.Node{}, fiber.StatusNotFound, ErrNotFound
		}
		return nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToGetNode
	}
	if node.DeletedAt.Valid {
		return nodes.Node{}, fiber.StatusNotFound, ErrNotFound
	}
	allowed, err := e.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: nodeID, UserID: userID})
	if err != nil {
		return nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions
	}
	if !allowed {
		return nodes.Node{}, fiber.StatusForbidden, ErrReadNotAllowed
	}
	return node, 0, ""
}

func (e *Entity) ownedShareableNode(ctx context.Context, userID, nodeID int64) (nodes.Node, int, string) {
	node, err := e.drive.OwnedShareableNode(ctx, userID, nodeID)
	if err != nil {
		return nodes.Node{}, drive.StatusOf(err), err.Error()
	}
	return node, 0, ""
}
