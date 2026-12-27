package nodes

import (
	"errors"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// ListRecentFiles returns recently opened files for the current user
// @ID listRecentFiles
// @Summary      List recent files
// @Description  Returns recently opened files for the current user, ordered by most recently opened first. Deleted or inaccessible files are excluded.
// @Tags         nodes
// @Produce      json
// @Success      200      {array}   RecentFileItem
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/recent-files [get]
func (e *Entity) ListRecentFiles(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	rows, err := e.nodes.ListRecentFiles(c.Context(), nodes.ListRecentFilesParams{
		UserID:   uid,
		PageSize: recentFilesLimit,
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListRecentFiles)
	}
	out := make([]RecentFileItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, recentFileFromRow(row))
	}
	return c.JSON(out)
}

// RecordRecentFile records a recently opened file
// @ID recordRecentFile
// @Summary      Record recent file
// @Description  Records that the current user opened a file.
// @Tags         nodes
// @Produce      json
// @Param        id   path      string  true  "File id"
// @Success      204
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/recent-files/{id} [put]
func (e *Entity) RecordRecentFile(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}

	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	if node.DeletedAt.Valid {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	if node.Kind != nodes.NodeKindFile {
		return api.Error(c, fiber.StatusBadRequest, ErrNotAFile)
	}

	ok, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !ok {
		return api.Error(c, fiber.StatusForbidden, ErrReadNotAllowed)
	}

	if err := e.nodes.RecordRecentFile(c.Context(), nodes.RecordRecentFileParams{UserID: uid, NodeID: id}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRecordRecentFile)
	}
	_ = e.nodes.TrimRecentFiles(c.Context(), nodes.TrimRecentFilesParams{UserID: uid, Keep: recentFilesKeep})
	return c.SendStatus(fiber.StatusNoContent)
}

// ListFavoriteFolders returns favorite folders for the current user
// @ID listFavoriteFolders
// @Summary      List favorite folders
// @Description  Returns favorite folders for the current user. Deleted or inaccessible folders are excluded.
// @Tags         nodes
// @Produce      json
// @Success      200      {array}   FolderItem
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/favorite-folders [get]
func (e *Entity) ListFavoriteFolders(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	rows, err := e.nodes.ListFavoriteFolders(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListFavoriteFolders)
	}
	out := make([]FolderItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, folderFromFavorite(row))
	}
	return c.JSON(out)
}

// AddFavoriteFolder adds a folder to favorites
// @ID addFavoriteFolder
// @Summary      Add favorite folder
// @Description  Adds a folder to the current user's favorites.
// @Tags         nodes
// @Produce      json
// @Param        id   path      string  true  "Folder id"
// @Success      204
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/favorite-folders/{id} [put]
func (e *Entity) AddFavoriteFolder(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}

	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	if node.DeletedAt.Valid {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	if node.Kind != nodes.NodeKindFolder {
		return api.Error(c, fiber.StatusBadRequest, ErrNotAFolder)
	}

	ok, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !ok {
		return api.Error(c, fiber.StatusForbidden, ErrReadNotAllowed)
	}

	if err := e.nodes.AddFavoriteFolder(c.Context(), nodes.AddFavoriteFolderParams{UserID: uid, NodeID: id}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToAddFavoriteFolder)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// RemoveFavoriteFolder removes a folder from favorites
// @ID removeFavoriteFolder
// @Summary      Remove favorite folder
// @Description  Removes a folder from the current user's favorites.
// @Tags         nodes
// @Produce      json
// @Param        id   path      string  true  "Folder id"
// @Success      204
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/favorite-folders/{id} [delete]
func (e *Entity) RemoveFavoriteFolder(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	if err := e.nodes.RemoveFavoriteFolder(c.Context(), nodes.RemoveFavoriteFolderParams{UserID: uid, NodeID: id}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRemoveFavoriteFolder)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ListStarredNodes returns starred files and folders for the current user
// @ID listStarredNodes
// @Summary      List starred nodes
// @Description  Returns starred files and folders for the current user. Deleted or inaccessible nodes are excluded.
// @Tags         nodes
// @Produce      json
// @Success      200      {object}  ResponseListing
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/starred [get]
func (e *Entity) ListStarredNodes(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	rows, err := e.nodes.ListStarredNodes(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListStarredNodes)
	}
	out := ResponseListing{Folders: []FolderItem{}, Files: []FileItem{}}
	for _, row := range rows {
		switch row.Kind {
		case nodes.NodeKindFile:
			out.Files = append(out.Files, fileFromStarredNode(row))
		case nodes.NodeKindFolder:
			out.Folders = append(out.Folders, folderFromStarredNode(row))
		}
	}
	return c.JSON(out)
}

// AddStarredNode adds a file or folder to starred
// @ID addStarredNode
// @Summary      Add starred node
// @Description  Adds a file or folder to the current user's starred items.
// @Tags         nodes
// @Produce      json
// @Param        id   path      string  true  "Node id"
// @Success      204
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/starred/{id} [put]
func (e *Entity) AddStarredNode(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}

	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	if node.DeletedAt.Valid {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	if node.Kind != nodes.NodeKindFile && node.Kind != nodes.NodeKindFolder {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}

	ok, err := e.nodes.CanReadNode(c.Context(), nodes.CanReadNodeParams{NodeID: id, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions)
	}
	if !ok {
		return api.Error(c, fiber.StatusForbidden, ErrReadNotAllowed)
	}

	if err := e.nodes.AddStarredNode(c.Context(), nodes.AddStarredNodeParams{UserID: uid, NodeID: id}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToAddStarredNode)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// RemoveStarredNode removes a file or folder from starred
// @ID removeStarredNode
// @Summary      Remove starred node
// @Description  Removes a file or folder from the current user's starred items.
// @Tags         nodes
// @Produce      json
// @Param        id   path      string  true  "Node id"
// @Success      204
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/starred/{id} [delete]
func (e *Entity) RemoveStarredNode(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	if err := e.nodes.RemoveStarredNode(c.Context(), nodes.RemoveStarredNodeParams{UserID: uid, NodeID: id}); err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRemoveStarredNode)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
