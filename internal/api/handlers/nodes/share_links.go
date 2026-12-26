package nodes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	storagepkg "github.com/FlameInTheDark/folio/internal/storage"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxShareLinkTTLSeconds = int64(10 * 365 * 24 * time.Hour / time.Second)
	shareLinkCacheTTL      = 20 * time.Second
	shareLinkVersionKey    = "sharelinks:version"
)

type cachedShareLinkResolution struct {
	Link nodes.ShareLink `json:"link"`
	Root nodes.Node      `json:"root"`
}

func newShareLinkToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashShareLinkToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func shareLinkExpired(link nodes.ShareLink, now time.Time) bool {
	return link.ExpiresAt.Valid && !link.ExpiresAt.Time.After(now)
}

func shareLinkView(link nodes.ShareLink, url string, now time.Time) ShareLink {
	status := "active"
	if shareLinkExpired(link, now) {
		status = "expired"
	}
	view := ShareLink{
		ID:     link.ID,
		NodeID: link.NodeID,
		Mode:   link.Mode,
		Role:   string(link.Role),
		Status: status,
	}
	if link.ExpiresAt.Valid {
		expires := link.ExpiresAt.Time
		view.ExpiresAt = &expires
	}
	if link.CreatedAt.Valid {
		view.CreatedAt = link.CreatedAt.Time
	}
	view.URL = url
	return view
}

func (e *Entity) publicShareBaseURL() string {
	if e.admin != nil {
		if value := strings.TrimRight(strings.TrimSpace(e.admin.PublicURL()), "/"); value != "" {
			return value
		}
	}
	return "http://localhost:3000"
}

func (e *Entity) shareURL(token string) string {
	return fmt.Sprintf("%s/#/share/%s", e.publicShareBaseURL(), token)
}

func timePtrFromPG(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

// ListShareLinks lists share links created for a node
// @ID listNodeShareLinks
// @Summary      List share links
// @Description  Returns all public/URL share links created for a file or folder. Only the owner can manage share links.
// @Tags         nodes
// @Produce      json
// @Param        id path string true "Node id"
// @Success      200 {object} ResponseShareLinks
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/share-links [get]
func (e *Entity) ListShareLinks(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	if _, status, message := e.ownedShareableNode(c.Context(), uid, id); status != 0 {
		return api.Error(c, status, message)
	}
	rows, err := e.nodes.ListShareLinksForNode(c.Context(), id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListNodeShares)
	}
	now := time.Now()
	items := make([]ShareLink, 0, len(rows))
	for _, row := range rows {
		items = append(items, shareLinkView(row, "", now))
	}
	return c.JSON(ResponseShareLinks{Items: items})
}

// CreateShareLink creates a share link for a node
// @ID createNodeShareLink
// @Summary      Create a share link
// @Description  Creates a URL share link for a file or folder. Mode "everyone" allows anyone with the link to view/download it without signing in. Mode "permitted" requires sign-in and existing access. ttl_seconds = 0 means never expires.
// @Tags         nodes
// @Accept       json
// @Produce      json
// @Param        id      path string           true "Node id"
// @Param        request body RequestShareLink true "Share link mode and TTL"
// @Success      201     {object} ShareLink
// @Failure      400     {object} api.ApiErrorResponse
// @Failure      401     {object} api.ApiErrorResponse
// @Failure      403     {object} api.ApiErrorResponse
// @Failure      404     {object} api.ApiErrorResponse
// @Failure      500     {object} api.ApiErrorResponse
// @Router       /nodes/{id}/share-links [post]
func (e *Entity) CreateShareLink(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	param := new(RequestShareLink)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	mode := strings.ToLower(strings.TrimSpace(param.Mode))
	if mode == "" {
		mode = "permitted"
	}
	if mode != "everyone" && mode != "permitted" {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if param.TTLSeconds < 0 || param.TTLSeconds > maxShareLinkTTLSeconds {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if _, status, message := e.ownedShareableNode(c.Context(), uid, id); status != 0 {
		return api.Error(c, status, message)
	}
	token, err := newShareLinkToken()
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdateNodeShare)
	}
	now := time.Now()
	var expiresAt pgtype.Timestamptz
	if param.TTLSeconds > 0 {
		expiresAt = pgtype.Timestamptz{Time: now.Add(time.Duration(param.TTLSeconds) * time.Second), Valid: true}
	}
	link, err := e.nodes.CreateShareLink(c.Context(), nodes.CreateShareLinkParams{
		ID:        e.id.Generate().Int64(),
		NodeID:    id,
		TokenHash: hashShareLinkToken(token),
		Role:      nodes.ShareRoleViewer,
		Mode:      mode,
		ExpiresAt: expiresAt,
		CreatedBy: uid,
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdateNodeShare)
	}
	return c.Status(fiber.StatusCreated).JSON(shareLinkView(link, e.shareURL(token), now))
}

// DeleteShareLink deletes a node share link
// @ID deleteNodeShareLink
// @Summary      Delete a share link
// @Description  Permanently deletes a share link so the URL can no longer be used. Only the owner can manage share links.
// @Tags         nodes
// @Param        id     path string true "Node id"
// @Param        linkId path string true "Share link id"
// @Success      204
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      403 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /nodes/{id}/share-links/{linkId} [delete]
func (e *Entity) DeleteShareLink(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	linkID, err := strconv.ParseInt(c.Params("linkId"), 10, 64)
	if err != nil || linkID <= 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if _, status, message := e.ownedShareableNode(c.Context(), uid, id); status != 0 {
		return api.Error(c, status, message)
	}
	n, err := e.nodes.DeleteShareLink(c.Context(), nodes.DeleteShareLinkParams{ID: linkID, NodeID: id})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRemoveNodeShare)
	}
	if n == 0 {
		return api.Error(c, fiber.StatusNotFound, ErrNotFound)
	}
	if e.cache != nil {
		e.cache.Bump(c.Context(), shareLinkVersionKey)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (e *Entity) resolveShareLink(ctx context.Context, token string, userID int64) (nodes.ShareLink, nodes.Node, int, string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nodes.ShareLink{}, nodes.Node{}, fiber.StatusNotFound, ErrNotFound
	}
	tokenHash := hashShareLinkToken(token)
	cacheKey := ""
	if e.cache != nil {
		cacheKey = fmt.Sprintf("sharelinks:resolve:%d:%s:%d", e.cache.Version(ctx, shareLinkVersionKey), tokenHash, userID)
		var cached cachedShareLinkResolution
		if e.cache.GetJSON(ctx, cacheKey, &cached) {
			if shareLinkExpired(cached.Link, time.Now()) {
				return nodes.ShareLink{}, nodes.Node{}, fiber.StatusGone, ErrShareLinkExpired
			}
			return cached.Link, cached.Root, 0, ""
		}
	}
	link, err := e.nodes.GetShareLinkByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.ShareLink{}, nodes.Node{}, fiber.StatusNotFound, ErrNotFound
		}
		return nodes.ShareLink{}, nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToGetNode
	}
	if shareLinkExpired(link, time.Now()) {
		return nodes.ShareLink{}, nodes.Node{}, fiber.StatusGone, ErrShareLinkExpired
	}
	root, err := e.nodes.GetNode(ctx, link.NodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nodes.ShareLink{}, nodes.Node{}, fiber.StatusNotFound, ErrNotFound
		}
		return nodes.ShareLink{}, nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToGetNode
	}
	if root.DeletedAt.Valid {
		return nodes.ShareLink{}, nodes.Node{}, fiber.StatusNotFound, ErrNotFound
	}
	if link.Mode == "permitted" {
		if userID <= 0 {
			return nodes.ShareLink{}, nodes.Node{}, fiber.StatusUnauthorized, ErrAuthenticationRequired
		}
		allowed, err := e.nodes.CanReadNode(ctx, nodes.CanReadNodeParams{NodeID: root.ID, UserID: userID})
		if err != nil {
			return nodes.ShareLink{}, nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToCheckWritePermissions
		}
		if !allowed {
			return nodes.ShareLink{}, nodes.Node{}, fiber.StatusForbidden, ErrReadNotAllowed
		}
	}
	if cacheKey != "" {
		e.cache.SetJSON(ctx, cacheKey, cachedShareLinkResolution{Link: link, Root: root}, shareLinkCacheTTL)
	}
	return link, root, 0, ""
}

func publicShareNodeFromNode(node nodes.Node) PublicShareNode {
	return PublicShareNode{
		ID:         node.ID,
		Kind:       string(node.Kind),
		Name:       node.Name,
		SizeBytes:  valueOrZero(node.SizeBytes),
		MimeType:   valueOrEmpty(node.MimeType),
		ModifiedAt: node.ModifiedAt.Time,
		Icon:       node.Icon,
		Color:      node.Color,
	}
}

func (e *Entity) shareNodeInScope(ctx context.Context, rootID, nodeID int64) (nodes.Node, int, string) {
	allowed, err := e.nodes.IsNodeInSubtree(ctx, nodes.IsNodeInSubtreeParams{RootID: rootID, NodeID: nodeID})
	if err != nil {
		return nodes.Node{}, fiber.StatusInternalServerError, ErrUnableToGetNode
	}
	if !allowed {
		return nodes.Node{}, fiber.StatusNotFound, ErrNotFound
	}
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
	return node, 0, ""
}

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
	link, root, status, message := e.resolveShareLink(c.Context(), c.Params("token"), auth.UserIDFrom(c))
	if status != 0 {
		return api.Error(c, status, message)
	}
	owner, err := e.nodes.GetUserProfileByID(c.Context(), root.OwnerID)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetNode)
	}
	return c.JSON(PublicShare{
		ID:        link.ID,
		Mode:      link.Mode,
		ExpiresAt: timePtrFromPG(link.ExpiresAt),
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
	_, root, status, message := e.resolveShareLink(c.Context(), c.Params("token"), auth.UserIDFrom(c))
	if status != 0 {
		return api.Error(c, status, message)
	}
	nid, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.shareNodeInScope(c.Context(), root.ID, nid)
	if status != 0 {
		return api.Error(c, status, message)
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
	_, root, status, message := e.resolveShareLink(c.Context(), c.Params("token"), auth.UserIDFrom(c))
	if status != 0 {
		return api.Error(c, status, message)
	}
	nid, err := nodeID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidNodeID)
	}
	node, status, message := e.shareNodeInScope(c.Context(), root.ID, nid)
	if status != 0 {
		return api.Error(c, status, message)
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
