package admin

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

// ListMembers lists workspace members
// @ID listAdminMembers
// @Summary      List workspace members
// @Description  Returns all members with role, disabled state, and storage usage.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminResponseMembers
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/members [get]
func (e *Entity) ListMembers(c fiber.Ctx) error {
	members, err := e.svc.ListMembers(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list members")
	}
	items := make([]AdminMember, 0, len(members))
	for _, member := range members {
		items = append(items, convertMember(member))
	}
	return c.JSON(AdminResponseMembers{Items: items})
}

// UpdateMember updates a member's role or disabled state
// @ID updateAdminMember
// @Summary      Update a member
// @Description  Promotes/demotes a system administrator or disables/reactivates a member. The last active administrator cannot be removed or disabled.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        id      path string                   true "Member ID"
// @Param        request body AdminRequestUpdateMember true "Member changes"
// @Success      200     {object}  AdminMember
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      403     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      409     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /admin/members/{id} [patch]
func (e *Entity) UpdateMember(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid member id")
	}
	param := new(AdminRequestUpdateMember)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	if param.SystemAdmin == nil && param.Disabled == nil {
		return api.Error(c, fiber.StatusBadRequest, "no changes supplied")
	}
	actorID := auth.UserIDFrom(c)
	result, err := e.svc.UpdateMember(c.Context(), actorID, id, param.SystemAdmin, param.Disabled)
	if err != nil {
		return writeServiceError(c, err, "unable to update member")
	}
	if e.kratosAdmin != nil && result.KratosID != "" {
		kctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if result.NowDisabled {
			if err := e.kratosAdmin.RevokeSessions(kctx, result.KratosID); err != nil {
				slog.Warn("unable to revoke disabled member sessions", slog.Int64("member_id", id), slog.String("error", err.Error()))
			}
			if err := e.kratosAdmin.SetIdentityState(kctx, result.KratosID, false); err != nil {
				slog.Warn("unable to mark kratos identity inactive", slog.Int64("member_id", id), slog.String("error", err.Error()))
			}
		} else if result.NowActive {
			if err := e.kratosAdmin.SetIdentityState(kctx, result.KratosID, true); err != nil {
				slog.Warn("unable to mark kratos identity active", slog.Int64("member_id", id), slog.String("error", err.Error()))
			}
		}
	}
	return c.JSON(convertMember(result.Member))
}

// RevokeMemberSessions revokes all sessions for a member
// @ID revokeAdminMemberSessions
// @Summary      Revoke member sessions
// @Description  Signs a member out of all active Kratos sessions.
// @Tags         admin
// @Param        id path string true "Member ID"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      502  {object}  api.ApiErrorResponse
// @Router       /admin/members/{id}/revoke-sessions [post]
func (e *Entity) RevokeMemberSessions(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid member id")
	}
	kratosID, err := e.svc.GetMemberKratosID(c.Context(), id)
	if err != nil {
		return writeServiceError(c, err, "unable to load member")
	}
	if e.kratosAdmin == nil {
		return api.Error(c, fiber.StatusBadGateway, "kratos admin api is unavailable")
	}
	kctx, cancel := context.WithTimeout(c.Context(), 8*time.Second)
	defer cancel()
	if err := e.kratosAdmin.RevokeSessions(kctx, kratosID); err != nil {
		return api.Error(c, fiber.StatusBadGateway, "unable to revoke member sessions")
	}
	_ = e.svc.Audit(c.Context(), auth.UserIDFrom(c), "member.sessions_revoked", "member", strconv.FormatInt(id, 10), nil)
	e.svc.InvalidateAuthCache(c.Context())
	return c.SendStatus(fiber.StatusNoContent)
}
