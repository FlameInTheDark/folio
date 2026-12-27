package admin

import (
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

// GetSettings returns admin settings
// @ID getAdminSettings
// @Summary      Get admin settings
// @Description  Returns all instance settings and the optimistic concurrency version.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminResponseSettings
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/settings [get]
func (e *Entity) GetSettings(c fiber.Ctx) error {
	settings, version, err := e.svc.GetSettingsWithVersion(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to get settings")
	}
	return c.JSON(AdminResponseSettings{Settings: convertSettings(settings), Version: version})
}

// UpdateSettings updates admin settings
// @ID updateAdminSettings
// @Summary      Update admin settings
// @Description  Validates and saves instance settings. Requires the current settings version and returns 409 on conflict.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        request body AdminRequestSettings true "Updated settings"
// @Success      200  {object}  AdminResponseSettings
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/settings [patch]
func (e *Entity) UpdateSettings(c fiber.Ctx) error {
	param := new(AdminRequestSettings)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	actorID := auth.UserIDFrom(c)
	settings, version, err := e.svc.SaveSettings(c.Context(), actorID, param.Version, convertSettingsToService(param.Settings))
	if err != nil {
		return writeServiceError(c, err, "unable to update settings")
	}
	return c.JSON(AdminResponseSettings{Settings: convertSettings(settings), Version: version})
}
