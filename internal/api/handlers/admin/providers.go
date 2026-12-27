package admin

import (
	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

// ListProviders lists configured AI providers
// @ID listAdminAIProviders
// @Summary      List AI providers
// @Description  Returns configured AI providers without API keys.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminResponseProviders
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers [get]
func (e *Entity) ListProviders(c fiber.Ctx) error {
	providers, err := e.svc.ListProviders(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list providers")
	}
	items := make([]AdminProvider, 0, len(providers))
	for _, provider := range providers {
		items = append(items, convertProvider(provider))
	}
	return c.JSON(AdminResponseProviders{Items: items})
}

// CreateProvider creates an AI provider
// @ID createAdminAIProvider
// @Summary      Create an AI provider
// @Description  Adds an AI provider. Supports Ollama, OpenRouter, and custom OpenAI-compatible API providers.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        request body AdminRequestProvider true "Provider configuration"
// @Success      201  {object}  AdminProvider
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers [post]
func (e *Entity) CreateProvider(c fiber.Ctx) error {
	param := new(AdminRequestProvider)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	provider, err := e.svc.CreateProvider(c.Context(), auth.UserIDFrom(c), adminservice.ProviderInput{
		Kind: param.Kind, Name: param.Name, BaseURL: param.BaseURL, APIKey: param.APIKey, Enabled: param.Enabled,
	})
	if err != nil {
		return writeServiceError(c, err, "unable to create provider")
	}
	return c.Status(fiber.StatusCreated).JSON(convertProvider(provider))
}

// UpdateProvider updates an AI provider
// @ID updateAdminAIProvider
// @Summary      Update an AI provider
// @Description  Updates provider name, base URL, API key, or enabled state.
// @Tags         admin
// @Accept       json
// @Produce      json
// @Param        id      path string               true "Provider ID"
// @Param        request body AdminRequestProvider true "Provider configuration"
// @Success      200     {object}  AdminProvider
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      403     {object}  api.ApiErrorResponse
// @Failure      404     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers/{id} [patch]
func (e *Entity) UpdateProvider(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
	}
	param := new(AdminRequestProvider)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "bad request")
	}
	provider, err := e.svc.UpdateProvider(c.Context(), auth.UserIDFrom(c), id, adminservice.ProviderInput{
		Kind: param.Kind, Name: param.Name, BaseURL: param.BaseURL, APIKey: param.APIKey, Enabled: param.Enabled,
	})
	if err != nil {
		return writeServiceError(c, err, "unable to update provider")
	}
	return c.JSON(convertProvider(provider))
}

// DeleteProvider deletes an AI provider
// @ID deleteAdminAIProvider
// @Summary      Delete an AI provider
// @Description  Deletes an AI provider that is not currently selected in AI settings.
// @Tags         admin
// @Param        id path string true "Provider ID"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers/{id} [delete]
func (e *Entity) DeleteProvider(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
	}
	if err := e.svc.DeleteProvider(c.Context(), auth.UserIDFrom(c), id); err != nil {
		return writeServiceError(c, err, "unable to delete provider")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// TestProvider tests connectivity to an AI provider
// @ID testAdminAIProvider
// @Summary      Test an AI provider
// @Description  Calls the provider model listing endpoint and reports success or the connection error.
// @Tags         admin
// @Produce      json
// @Param        id path string true "Provider ID"
// @Success      200  {object}  AdminProviderTestResponse
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Router       /admin/ai/providers/{id}/test [post]
func (e *Entity) TestProvider(c fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
	}
	runtime := e.svc.Runtime()
	if runtime == nil {
		return c.JSON(AdminProviderTestResponse{OK: false, Error: "AI runtime is unavailable"})
	}
	if err := runtime.TestProvider(c.Context(), id); err != nil {
		return c.JSON(AdminProviderTestResponse{OK: false, Error: err.Error()})
	}
	return c.JSON(AdminProviderTestResponse{OK: true})
}
