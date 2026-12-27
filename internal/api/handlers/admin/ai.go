package admin

import (
	"log/slog"
	"strconv"
	"strings"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

// AIStatus returns AI runtime status
// @ID getAdminAIStatus
// @Summary      Get AI and indexing status
// @Description  Reports runtime model availability, provider errors, and file indexing counts.
// @Tags         admin
// @Produce      json
// @Success      200  {object}  AdminAIStatus
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/status [get]
func (e *Entity) AIStatus(c fiber.Ctx) error {
	runtime := e.svc.Runtime()
	if runtime == nil {
		return api.Error(c, fiber.StatusServiceUnavailable, "AI runtime is unavailable")
	}
	status, err := runtime.Status(c.Context())
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to get AI status")
	}
	return c.JSON(AdminAIStatus{
		Enabled: status.Enabled, Provider: convertProvider(status.Provider),
		ProviderHealthy: status.ProviderHealthy, ProviderError: status.ProviderError,
		EmbeddingAvailable: status.EmbeddingAvailable, EmbeddingModel: status.EmbeddingModel,
		EmbeddingDimensions: status.EmbeddingDimensions, EmbeddingError: status.EmbeddingError,
		ChatAvailable: status.ChatAvailable, ChatModel: status.ChatModel,
		ChatToolsEnabled: status.ChatToolsEnabled, ChatVisionEnabled: status.ChatVisionEnabled,
		ChatAudioEnabled: status.ChatAudioEnabled,
		ChatReason:       status.ChatReason, ProcessMedia: status.ProcessMedia,
		Counts: AdminCounts{
			Total: status.Counts.Total, Pending: status.Counts.Pending, Processing: status.Counts.Processing,
			Indexed: status.Counts.Indexed, Failed: status.Counts.Failed, Skipped: status.Counts.Skipped,
		},
		LastAppliedAt: status.LastAppliedAt,
	})
}

// Reindex queues all files for AI indexing
// @ID adminReindex
// @Summary      Reindex all files
// @Description  Marks all active files as pending and queues them for embedding ingestion and search indexing.
// @Tags         admin
// @Produce      json
// @Success      202  {object}  AdminReindexResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      409  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/reindex [post]
func (e *Entity) Reindex(c fiber.Ctx) error {
	runtime := e.svc.Runtime()
	if runtime == nil {
		return api.Error(c, fiber.StatusServiceUnavailable, "AI runtime is unavailable")
	}
	queued, err := runtime.ReindexAll(c.Context(), auth.UserIDFrom(c), "admin_requested")
	if err != nil {
		if strings.Contains(err.Error(), "disabled") {
			return api.Error(c, fiber.StatusConflict, err.Error())
		}
		slog.Error("admin reindex failed", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, "unable to start reindex")
	}
	return c.Status(fiber.StatusAccepted).JSON(AdminReindexResponse{Queued: queued})
}

// ListModels lists models available on an AI provider
// @ID listAdminAIModels
// @Summary      List provider models
// @Description  Returns installed models and their capabilities for the selected provider.
// @Tags         admin
// @Produce      json
// @Param        provider_id query string false "Provider ID (defaults to the selected provider)"
// @Success      200  {object}  AdminResponseModels
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /admin/ai/models [get]
func (e *Entity) ListModels(c fiber.Ctx) error {
	providerID := int64(0)
	if raw := strings.TrimSpace(c.Query("provider_id")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return api.Error(c, fiber.StatusBadRequest, "invalid provider id")
		}
		providerID = parsed
	}
	if providerID == 0 {
		settings, err := e.svc.GetSettings(c.Context())
		if err != nil {
			return api.Error(c, fiber.StatusInternalServerError, "unable to get settings")
		}
		providerID = settings.AI.ProviderID
	}
	runtime := e.svc.Runtime()
	if runtime == nil {
		return api.Error(c, fiber.StatusServiceUnavailable, "AI runtime is unavailable")
	}
	models, err := runtime.ListModels(c.Context(), providerID)
	if err != nil {
		return api.Error(c, fiber.StatusBadGateway, "unable to list provider models")
	}
	items := make([]AdminModel, 0, len(models))
	for _, model := range models {
		items = append(items, modelView(model))
	}
	return c.JSON(AdminResponseModels{Items: items})
}
