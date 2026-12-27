package admin

import (
	"errors"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/gofiber/fiber/v3"
)

func parseID(c fiber.Ctx) (int64, error) {
	return api.PathID(c, "id")
}

func queryInt(c fiber.Ctx, name string, fallback int) int {
	n, err := api.QueryInt(c, name, fallback)
	if err != nil {
		return fallback
	}
	return n
}

func writeServiceError(c fiber.Ctx, err error, fallback string) error {
	switch {
	case errors.Is(err, adminservice.ErrVersionConflict), errors.Is(err, adminservice.ErrLastAdmin), errors.Is(err, adminservice.ErrInvitationGone), errors.Is(err, adminservice.ErrEmailExists):
		return api.Error(c, fiber.StatusConflict, err.Error())
	case errors.Is(err, adminservice.ErrNotFound):
		return api.Error(c, fiber.StatusNotFound, err.Error())
	case errors.Is(err, adminservice.ErrInvalidInput), errors.Is(err, adminservice.ErrInvalidSettings), errors.Is(err, adminservice.ErrInvalidProvider):
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	default:
		return api.Error(c, fiber.StatusInternalServerError, fallback)
	}
}
