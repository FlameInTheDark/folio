package admin

import (
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

// ListInvitations lists invitations
// @ID listAdminInvitations
// @Summary      List invitations
// @Description  Returns pending, accepted, revoked, and expired invitations.
// @Tags         admin
// @Produce      json
// @Param        limit  query int false "Page size" minimum(1) maximum(500) default(200)
// @Param        offset query int false "Offset" minimum(0) default(0)
// @Success      200  {object}  AdminResponseInvitations
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/invitations [get]
func (e *Entity) ListInvitations(c fiber.Ctx) error {
	items, err := e.svc.ListInvitations(c.Context(), queryInt(c, "limit", 200), queryInt(c, "offset", 0))
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list invitations")
	}
	out := make([]AdminInvitation, 0, len(items))
	for _, item := range items {
		out = append(out, convertInvitation(item))
	}
	return c.JSON(AdminResponseInvitations{Items: out})
}

// CreateInvitation creates a workspace invitation
// @ID createAdminInvitation
// @Summary      Create an invitation
// @Description  Creates an invitation and returns a copyable invite link. If SMTP is configured, an invitation email is also sent.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        request body AdminRequestInvitation true "Invitation details"
// @Success      201  {object}  AdminInvitationDelivery
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/invitations [post]
func (e *Entity) CreateInvitation(c fiber.Ctx) error {
	param := new(AdminRequestInvitation)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	actorID := auth.UserIDFrom(c)
	delivery, err := e.svc.CreateInvitation(c.Context(), actorID, param.Email, param.SystemAdmin, param.ExpiresInDays)
	if err != nil {
		return writeServiceError(c, err, "unable to create invitation")
	}
	return c.Status(fiber.StatusCreated).JSON(convertInvitationDelivery(delivery))
}

// ResendInvitation rotates and resends an invitation
// @ID resendAdminInvitation
// @Summary      Resend an invitation
// @Description  Rotates the invite token, extends expiry, and returns a new copyable link. Sends email when SMTP is configured.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        id      path string                         true "Invitation ID"
// @Param        request body AdminRequestResendInvitation false "New expiry"
// @Success      200     {object}  AdminInvitationDelivery
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      403     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      409     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /admin/invitations/{id}/resend [post]
func (e *Entity) ResendInvitation(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid invitation id")
	}
	param := new(AdminRequestResendInvitation)
	_ = c.Bind().Body(param)
	delivery, err := e.svc.ResendInvitation(c.Context(), auth.UserIDFrom(c), id, param.ExpiresInDays)
	if err != nil {
		return writeServiceError(c, err, "unable to resend invitation")
	}
	return c.JSON(convertInvitationDelivery(delivery))
}

// RevokeInvitation revokes a pending invitation
// @ID revokeAdminInvitation
// @Summary      Revoke an invitation
// @Description  Revokes a pending invitation so its link can no longer be used.
// @Tags         admin
// @Param        id path string true "Invitation ID"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/invitations/{id} [delete]
func (e *Entity) RevokeInvitation(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid invitation id")
	}
	if err := e.svc.RevokeInvitation(c.Context(), auth.UserIDFrom(c), id); err != nil {
		return writeServiceError(c, err, "unable to revoke invitation")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
