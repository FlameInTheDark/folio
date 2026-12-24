package nodes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/notifications"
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
		IndexedAt:   timestampPtr(node.IndexedAt),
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
	if node.Kind == nodes.NodeKindRoot {
		return nodes.Node{}, fiber.StatusBadRequest, ErrBadRequest
	}
	if node.OwnerID != userID {
		return nodes.Node{}, fiber.StatusForbidden, ErrWriteNotAllowed
	}
	return node, 0, ""
}

// GetNode returns metadata and effective access for a readable node
// @ID getNode
// @Summary      Get node details
// @Description  Returns metadata, owner information, and the caller's effective role for a readable file or folder. Works for owned and shared nodes and is used when opening links by URL.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "Node id (snowflake id as string)"
// @Success      200 {object} NodeDetails
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id} [get]
func (e *Entity) GetNode(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.readableNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	details, err := e.detailsFromNode(c.Context(), e.nodes, uid, node)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(details)
}

// ListSharedNodes lists files and folders shared with the current user
// @ID listSharedNodes
// @Summary      List shared nodes
// @Description  Returns active files and folders shared directly with the current user, including owner information and effective role.
// @Tags         nodes
// @Produce      json
// @Success      200 {object} ResponseSharedNodes
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/shared [get]
func (e *Entity) ListSharedNodes(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	rows, err := e.nodes.ListSharedWithUser(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListSharedNodes)
	}
	items := make([]NodeDetails, 0, len(rows))
	for _, row := range rows {
		indexStatus := ""
		if row.Kind == nodes.NodeKindFile {
			indexStatus = row.IndexStatus
		}
		items = append(items, NodeDetails{
			ID:          row.ID,
			Kind:        string(row.Kind),
			Name:        row.Name,
			SizeBytes:   valueOrZero(row.SizeBytes),
			MimeType:    valueOrEmpty(row.MimeType),
			IndexStatus: indexStatus,
			ModifiedAt:  row.ModifiedAt.Time,
			IndexedAt:   timestampPtr(row.IndexedAt),
			HasACL:      row.HasAcl,
			Icon:        row.Icon,
			Color:       row.Color,
			ParentID:    parentIDString(row.ParentID),
			OwnerID:     row.OwnerID,
			OwnerName:   row.OwnerName,
			OwnerEmail:  row.OwnerEmail,
			Role:        row.Role,
		})
	}
	return c.JSON(ResponseSharedNodes{Items: items})
}

// ListNodeShares lists people with access to a node
// @ID listNodeShares
// @Summary      List node shares
// @Description  Returns the owner and all members with direct access to a file or folder. Only the owner can manage sharing.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "Node id"
// @Success      200 {object} ResponseNodeShares
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/shares [get]
func (e *Entity) ListNodeShares(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.ownedShareableNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	owner, err := e.nodes.GetUserProfileByID(c.Context(), node.OwnerID)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListNodeShares)
	}
	rows, err := e.nodes.ListNodeShares(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListNodeShares)
	}
	shares := make([]NodeShare, 0, len(rows))
	for _, row := range rows {
		shares = append(shares, NodeShare{
			ID:     row.ID,
			NodeID: id,
			UserID: row.PrincipalID,
			Name:   row.Name,
			Email:  row.Email,
			Role:   row.Role,
		})
	}
	return c.JSON(ResponseNodeShares{
		NodeID: id,
		Owner:  NodeOwner{ID: owner.ID, Name: owner.Name, Email: owner.Email},
		Shares: shares,
	})
}

// UpdateNodeShare adds or updates a member's share
// @ID upsertNodeShare
// @Summary      Share a node with a member
// @Description  Grants a workspace member viewer or editor access to a file or folder. Only the owner can manage sharing.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        id      path string            true "Node id"
// @Param        request body RequestNodeShare true "Member email and role"
// @Success      200     {object} NodeShare
// @Failure      400     {object} api.ApiErrorResponse
// @Failure      401     {object} api.ApiErrorResponse
// @Failure      403     {object} api.ApiErrorResponse
// @Failure      404     {object} api.ApiErrorResponse
// @Failure      500     {object} api.ApiErrorResponse
// @Router       /nodes/{id}/shares [put]
func (e *Entity) UpdateNodeShare(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	param := new(RequestNodeShare)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	email := strings.ToLower(strings.TrimSpace(param.Email))
	if email == "" {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	role := strings.ToLower(strings.TrimSpace(param.Role))
	if role == "" {
		role = "viewer"
	}
	if role != "viewer" && role != "editor" {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidShareRole)
	}
	node, status, message := e.ownedShareableNode(c.Context(), uid, id)
	if status != 0 {
		return api.Error(c, status, message)
	}
	target, err := e.nodes.FindShareUserByEmail(c.Context(), email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrMemberNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdateNodeShare)
	}
	if target.ID == node.OwnerID {
		return api.Error(c, fiber.StatusBadRequest, ErrCannotShareWithOwner)
	}
	if target.DisabledAt.Valid {
		return api.Error(c, fiber.StatusBadRequest, ErrMemberDisabled)
	}
	var saved nodes.UpsertNodeShareRow
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		q := e.nodes.WithTx(tx)
		row, err := q.UpsertNodeShare(c.Context(), nodes.UpsertNodeShareParams{
			ID:          e.id.Generate().Int64(),
			NodeID:      id,
			PrincipalID: target.ID,
			Role:        nodes.ShareRole(role),
		})
		if err != nil {
			return err
		}
		saved = row
		return q.RefreshHasACL(c.Context(), id)
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdateNodeShare)
	}
	if e.notifier != nil && target.ID != node.OwnerID {
		kind := "file"
		if node.Kind != nodes.NodeKindFile {
			kind = "folder"
		}
		if _, _, err := e.notifier.Create(c.Context(), notifications.Input{
			UserID:   target.ID,
			Type:     "file_shared",
			Category: "sharing",
			Title:    node.Name + " was shared with you",
			Body:     fmt.Sprintf("You have %s access", role),
			Data:     notifications.TargetData(kind, node.ID, map[string]any{"role": role}),
		}); err != nil {
			slog.Warn("unable to create share notification", slog.Int64("user_id", target.ID), slog.Int64("node_id", node.ID), slog.String("error", err.Error()))
		}
	}
	return c.JSON(NodeShare{
		ID:     saved.ID,
		NodeID: saved.NodeID,
		UserID: saved.PrincipalID,
		Name:   target.Name,
		Email:  target.Email,
		Role:   saved.Role,
	})
}

// RemoveNodeShare removes a member's share
// @ID removeNodeShare
// @Summary      Remove a node share
// @Description  Revokes a member's direct access to a file or folder. Only the owner can manage sharing.
// @Tags         nodes
// @Param        id     path string true "Node id"
// @Param        userId path string true "Member user id"
// @Success      204
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/shares/{userId} [delete]
func (e *Entity) RemoveNodeShare(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	targetID, err := strconv.ParseInt(c.Params("userId"), 10, 64)
	if err != nil || targetID <= 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if _, status, message := e.ownedShareableNode(c.Context(), uid, id); status != 0 {
		return api.Error(c, status, message)
	}
	err = pgx.BeginFunc(c.Context(), e.pool, func(tx pgx.Tx) error {
		q := e.nodes.WithTx(tx)
		n, err := q.DeleteNodeShare(c.Context(), nodes.DeleteNodeShareParams{
			NodeID:      id,
			PrincipalID: targetID,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return pgx.ErrNoRows
		}
		return q.RefreshHasACL(c.Context(), id)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRemoveNodeShare)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
