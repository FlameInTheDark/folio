package nodes

import (
	"errors"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// GetRoot
// @ID getRoot
// @Summary      Get root node
// @Description  Returns the caller's root node. Its id is the parent_id for uploads and new folders in the root.
// @Tags         nodes
// @Produce      json
// @Success      200  {object}  NodeInfo
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /nodes/root [get]
func (e *Entity) GetRoot(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	n, err := e.nodes.GetRootNode(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetRootNode)
	}

	return c.JSON(NodeInfo{
		ID:   n.ID,
		Kind: string(n.Kind),
		Name: n.Name,
	})
}

// CreateFolder creates a folder under a parent node
// @ID createFolder
// @Summary      Create folder
// @Description  Creates a folder under the given parent node.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        request  body      CreateFolderRequest  true  "Folder details"
// @Success      201      {object}  FolderItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      409      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/folders [post]
func (e *Entity) CreateFolder(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	param := new(CreateFolderRequest)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if param.ParentID <= 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}

	name, err := cleanNodeName(param.Name)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidName)
	}

	ok, err := e.nodes.CanWriteNode(c.Context(), nodes.CanWriteNodeParams{
		NodeID: param.ParentID,
		UserID: uid,
	})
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

	_, err = e.nodes.GetChildByName(c.Context(), nodes.GetChildByNameParams{
		ParentID: param.ParentID,
		Name:     name,
	})
	if err == nil {
		return api.Error(c, fiber.StatusConflict, ErrNameAlreadyExists)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetChildByName)
	}

	node, err := e.nodes.CreateFolder(c.Context(), nodes.CreateFolderParams{
		ID:       e.id.Generate().Int64(),
		ParentID: param.ParentID,
		Name:     name,
		Icon:     param.Icon,
		Color:    param.Color,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return api.Error(c, fiber.StatusConflict, ErrNameAlreadyExists)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCreateFolder)
	}

	return c.Status(fiber.StatusCreated).JSON(folderFromNode(node))
}

const recentFilesLimit = 50
const recentFilesKeep = 100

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

// GetFilesByIDs returns files by IDs
// @ID getFilesByIDs
// @Summary      Get files by IDs
// @Description  Returns readable, non-deleted files matching the provided IDs, preserving request order.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        request body RequestNodeIDs true "File IDs"
// @Success      200 {array} FileItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/files/by-ids [post]
func (e *Entity) GetFilesByIDs(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	param := new(RequestNodeIDs)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	ids, err := parseNodeIDs(param.IDs)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	rows, err := e.nodes.GetReadableNodesByIDs(c.Context(), nodes.GetReadableNodesByIDsParams{Ids: ids, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNodes)
	}
	byID := make(map[int64]nodes.GetReadableNodesByIDsRow, len(rows))
	for _, row := range rows {
		if row.Kind == nodes.NodeKindFile {
			byID[row.ID] = row
		}
	}
	out := make([]FileItem, 0, len(byID))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			out = append(out, fileFromReadableNode(row))
		}
	}
	return c.JSON(out)
}

// GetFoldersByIDs returns folders by IDs
// @ID getFoldersByIDs
// @Summary      Get folders by IDs
// @Description  Returns readable, non-deleted folders matching the provided IDs, preserving request order.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        request body RequestNodeIDs true "Folder IDs"
// @Success      200 {array} FolderItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /nodes/folders/by-ids [post]
func (e *Entity) GetFoldersByIDs(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	param := new(RequestNodeIDs)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	ids, err := parseNodeIDs(param.IDs)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	rows, err := e.nodes.GetReadableNodesByIDs(c.Context(), nodes.GetReadableNodesByIDsParams{Ids: ids, UserID: uid})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNodes)
	}
	byID := make(map[int64]nodes.GetReadableNodesByIDsRow, len(rows))
	for _, row := range rows {
		if row.Kind == nodes.NodeKindFolder {
			byID[row.ID] = row
		}
	}
	out := make([]FolderItem, 0, len(byID))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			out = append(out, folderFromReadableNode(row))
		}
	}
	return c.JSON(out)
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

// ListRootChildren returns list of nodes in root directory
// @ID getRootNodes
// @Summary      List root contents
// @Description  Folders are returned only when no cursor is sent. Files are paginated: send next_cursor back as cursor until it is absent.
// @Tags         nodes
// @Produce      json
// @Param        limit   query     int     false  "Page size"  minimum(1)  maximum(200)  default(50)
// @Param        cursor  query     string  false  "Opaque cursor from next_cursor of the previous response"
// @Success      200     {object}  ResponseListing
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /nodes/root/children [get]
func (e *Entity) ListRootChildren(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	cur, limit, err := pageParams(c)
	if err != nil {
		return err
	}

	out := ResponseListing{Folders: []FolderItem{}, Files: []FileItem{}}

	if cur == nil {
		rows, err := e.nodes.ListRootFolders(c.Context(), uid)
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetRootNodeFolders)
		}

		for _, f := range rows {
			out.Folders = append(out.Folders, folderFromRoot(f))
		}
		cur = &FileCursor{}
	}

	rows, err := e.nodes.ListRootFiles(c.Context(), nodes.ListRootFilesParams{
		OwnerID:   uid,
		AfterName: cur.Name,
		AfterID:   cur.ID,
		PageSize:  limit + 1,
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetRootNodeFiles)
	}
	files := make([]FileItem, 0, len(rows))
	for _, f := range rows {
		files = append(files, fileFromRoot(f))
	}
	out.Files, out.NextCursor = paginate(files, limit)
	return c.JSON(out)
}

// ListChildren
// @ID listChildren
// @Summary      List folder contents
// @Description  Folders are returned only when no cursor is sent. Files are paginated: send next_cursor back as cursor until it is absent.
// @Tags         nodes
// @Produce      json
// @Param        id      path      string  true   "Folder id (snowflake id as string)"
// @Param        limit   query     int     false  "Page size"  minimum(1)  maximum(200)  default(50)
// @Param        cursor  query     string  false  "Opaque cursor from next_cursor of the previous response"
// @Success      200     {object}  ResponseListing
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /nodes/{id}/children [get]
func (e *Entity) ListChildren(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	nid, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}

	cur, limit, err := pageParams(c)
	if err != nil {
		return err
	}

	if err := e.requireRead(c.Context(), uid, nid); err != nil {
		return api.Error(c, fiber.StatusForbidden, ErrReadNotAllowed)
	}

	list := ResponseListing{Folders: []FolderItem{}, Files: []FileItem{}}

	if cur == nil {
		rows, err := e.nodes.ListChildFolders(c.Context(), nid)
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNodeFolders)
		}

		for _, r := range rows {
			list.Folders = append(list.Folders, folderFromChild(r))
		}
		cur = &FileCursor{}
	}

	rows, err := e.nodes.ListChildFiles(c.Context(), nodes.ListChildFilesParams{
		ParentID:  nid,
		AfterName: cur.Name,
		AfterID:   cur.ID,
		PageSize:  limit + 1,
	})

	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrUnableToGetNodeFiles)
	}
	files := make([]FileItem, 0, len(rows))
	for _, r := range rows {
		files = append(files, fileFromChild(r))
	}

	list.Files, list.NextCursor = paginate(files, limit)
	return c.JSON(list)
}

// Ancestors
// @ID listAncestors
// @Summary      Get breadcrumbs
// @Description  Returns the path from the root to the node, root first. For shared nodes the list starts at the shared ancestor.
// @Tags         nodes
// @Produce      json
// @Param        id   path      string  true  "Node id (snowflake id as string)"
// @Success      200  {array}   Breadcrumb
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /nodes/{id}/ancestors [get]
func (e *Entity) Ancestors(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}

	if err := e.requireRead(c.Context(), uid, id); err != nil {
		return api.Error(c, fiber.StatusForbidden, ErrReadNotAllowed)
	}

	node, err := e.nodes.GetNode(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}

	rows, err := e.nodes.ListAncestors(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListAncestors)
	}

	if node.OwnerID != uid {
		shareRoot, err := e.nodes.FindShareRoot(c.Context(), nodes.FindShareRootParams{
			NodeID: id,
			UserID: uid,
		})
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetShareRoot)
		}
		for i, r := range rows {
			if r.ID == shareRoot {
				rows = rows[i:]
				break
			}
		}
	}

	out := make([]Breadcrumb, 0, len(rows))
	for _, r := range rows {
		out = append(out, Breadcrumb{
			ID:   r.ID,
			Name: r.Name,
			Kind: string(r.Kind),
		})
	}
	return c.JSON(out)
}
