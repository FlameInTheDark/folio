package admin

import (
	"strings"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/gofiber/fiber/v3"
)

// Instance returns public instance settings needed before login
// @ID getInstance
// @Summary      Get public instance settings
// @Description  Returns workspace name, registration mode, and safe default settings. Does not require authentication.
// @Tags         instance
// @Produce      json
// @Success      200  {object}  AdminPublicInstance
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /instance [get]
func (e *PublicEntity) Instance(c fiber.Ctx) error {
	settings, err := e.svc.GetSettings(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to get instance settings")
	}
	pub := settings.Public()
	return c.JSON(AdminPublicInstance{
		WorkspaceName: pub.WorkspaceName, InviteOnly: pub.InviteOnly, AIEnabled: pub.AIEnabled,
		AIDescriptionsEnabled:    pub.AIDescriptionsEnabled,
		IndexNewUploadsByDefault: pub.IndexNewUploadsByDefault, AIReingestOnUpdate: pub.AIReingestOnUpdate,
		MaxUploadBytes:    pub.MaxUploadBytes,
		DefaultQuotaBytes: pub.DefaultQuotaBytes, TrashRetentionDays: pub.TrashRetentionDays,
		Versioning: pub.Versioning, RequireMFA: pub.RequireMFA, WebDAVEnabled: pub.WebDAVEnabled,
		CalendarEnabled: pub.CalendarEnabled,
	})
}

// ValidateInvitation validates an invitation token
// @ID validateInvitation
// @Summary      Validate an invitation token
// @Description  Checks whether an invitation token is pending and still valid. Used by the registration page.
// @Tags         invitations
// @Produce      json
// @Param        token path string true "Invitation token"
// @Success      200  {object}  AdminInvitationValidation
// @Router       /auth/invitations/{token} [get]
func (e *PublicEntity) ValidateInvitation(c fiber.Ctx) error {
	token := strings.TrimSpace(c.Params("token"))
	validation := e.svc.ValidateInvitation(c.Context(), token)
	return c.JSON(AdminInvitationValidation{
		Valid: validation.Valid, Email: validation.Email, SystemAdmin: validation.SystemAdmin,
		ExpiresAt: validation.ExpiresAt, Reason: validation.Reason,
	})
}
