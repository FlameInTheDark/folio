package nodes

import (
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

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
	rows, err := e.drive.ListShareLinks(c.Context(), uid, id)
	if err != nil {
		return writeDriveError(c, err)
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
	link, token, err := e.drive.CreateShareLink(c.Context(), uid, id, param.Mode, param.TTLSeconds)
	if err != nil {
		return writeDriveError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(shareLinkView(link, e.shareURL(token), time.Now()))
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
	linkID, err := api.PathID(c, "linkId")
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if err := e.drive.DeleteShareLink(c.Context(), uid, id, linkID); err != nil {
		return writeDriveError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
