package nodes

import (
	"errors"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/helpers/pgconv"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	storagepkg "github.com/FlameInTheDark/folio/internal/storage"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

// ResolveShareLink resolves a public share token
// @ID resolveShareLink
// @Summary      Resolve a share link
// @Description  Resolves a share token and returns the shared root node metadata. Public links work without authentication; permitted links require an authenticated user with existing access.
// @Tags         share-links
// @Produce      json
// @Param        token path string true "Share token"
// @Success      200 {object} PublicShare
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      410 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /share-links/{token} [get]
func (e *Entity) ResolveShareLink(c fiber.Ctx) error {
	link, root, err := e.drive.ResolveShareLink(c.Context(), c.Params("token"), auth.UserIDFrom(c))
	if err != nil {
		return writeDriveError(c, err)
	}
	owner, err := e.nodes.GetUserProfileByID(c.Context(), root.OwnerID)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(PublicShare{
		ID:        link.ID,
		Mode:      link.Mode,
		ExpiresAt: pgconv.TimePtr(link.ExpiresAt),
		OwnerName: owner.Name,
		Root:      publicShareNodeFromNode(root),
	})
}

// ListShareLinkChildren lists children inside a shared folder
// @ID listShareLinkChildren
// @Summary      List shared folder contents
// @Description  Lists folders and files inside the shared root or a descendant folder. Access is scoped to the share token.
// @Tags         share-links
// @Produce      json
// @Param        token  path  string true  "Share token"
// @Param        id     path  string true  "Folder id inside the share"
// @Param        limit  query int    false "Page size" minimum(1) maximum(200) default(50)
// @Param        cursor query string false "Opaque cursor from next_cursor of the previous response"
// @Success      200 {object} ResponseListing
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      410 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /share-links/{token}/nodes/{id}/children [get]
func (e *Entity) ListShareLinkChildren(c fiber.Ctx) error {
	_, root, err := e.drive.ResolveShareLink(c.Context(), c.Params("token"), auth.UserIDFrom(c))
	if err != nil {
		return writeDriveError(c, err)
	}
	nid, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, err := e.drive.ShareNodeInScope(c.Context(), root.ID, nid)
	if err != nil {
		return writeDriveError(c, err)
	}
	if node.Kind == nodes.NodeKindFile {
		return api.Error(c, fiber.StatusBadRequest, ErrNotAFolder)
	}
	cur, limit, err := pageParams(c)
	if err != nil {
		return err
	}
	list := ResponseListing{Folders: []FolderItem{}, Files: []FileItem{}}
	if cur == nil {
		folders, err := e.nodes.ListChildFolders(c.Context(), nid)
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNodeFolders)
		}
		for _, row := range folders {
			list.Folders = append(list.Folders, folderFromChild(row))
		}
		cur = &FileCursor{}
	}
	files, err := e.nodes.ListChildFiles(c.Context(), nodes.ListChildFilesParams{
		ParentID:  nid,
		AfterName: cur.Name,
		AfterID:   cur.ID,
		PageSize:  limit + 1,
	})
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrUnableToGetNodeFiles)
	}
	items := make([]FileItem, 0, len(files))
	for _, row := range files {
		items = append(items, fileFromChild(row))
	}
	list.Files, list.NextCursor = paginate(items, limit)
	return c.JSON(list)
}

// DownloadShareLinkFile returns a download URL for a file inside a share
// @ID downloadShareLinkFile
// @Summary      Download a shared file
// @Description  Returns a short-lived presigned URL for a file inside the shared root. Works for public links and, with sign-in and permission, for permitted links.
// @Tags         share-links
// @Produce      json
// @Param        token  path  string true  "Share token"
// @Param        id     path  string true  "File id inside the share"
// @Param        inline query bool   false "Open in the browser instead of downloading" default(false)
// @Success      200 {object} ShareLinkDownloadResponse
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      410 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /share-links/{token}/nodes/{id}/download [get]
func (e *Entity) DownloadShareLinkFile(c fiber.Ctx) error {
	_, root, err := e.drive.ResolveShareLink(c.Context(), c.Params("token"), auth.UserIDFrom(c))
	if err != nil {
		return writeDriveError(c, err)
	}
	nid, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, err := e.drive.ShareNodeInScope(c.Context(), root.ID, nid)
	if err != nil {
		return writeDriveError(c, err)
	}
	if node.Kind != nodes.NodeKindFile {
		return api.Error(c, fiber.StatusBadRequest, ErrNotAFile)
	}
	blob, err := e.files.GetNodeBlob(c.Context(), nid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNodeBlob)
	}
	url, expiresAt, err := storagepkg.PresignGetCached(c.Context(), e.cache, e.storage, blob.S3Key, blob.MimeType, fiber.Query[bool](c, "inline", false))
	if err != nil {
		return api.Error(c, fiber.StatusInsufficientStorage, ErrUnableToGetObjectPresignedURL)
	}
	return c.JSON(ShareLinkDownloadResponse{URL: url, ExpiresAt: expiresAt})
}

// PublicShareLinkHandler registers unauthenticated/optionally-authenticated share routes.
type PublicShareLinkHandler struct {
	entity *Entity
}

func NewPublicShareLinkHandler(entity *Entity) *PublicShareLinkHandler {
	return &PublicShareLinkHandler{entity: entity}
}

func (h *PublicShareLinkHandler) Name() string {
	return ""
}

func (h *PublicShareLinkHandler) Register(r fiber.Router) {
	r.Get("/share-links/:token", h.entity.ResolveShareLink)
	r.Get("/share-links/:token/nodes/:id<int>/children", h.entity.ListShareLinkChildren)
	r.Get("/share-links/:token/nodes/:id<int>/download", h.entity.DownloadShareLinkFile)
}
