package calendar

import (
	"errors"
	"log/slog"

	"github.com/FlameInTheDark/folio/internal/api"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	"github.com/gofiber/fiber/v3"
)

const (
	ErrBadRequest               = "invalid request"
	ErrCalendarDisabled         = "Calendar is disabled"
	ErrInvalidCalendarID        = "invalid calendar id"
	ErrInvalidEventID           = "invalid event id"
	ErrInvalidShareID           = "invalid share id"
	ErrNameRequired             = "name is required"
	ErrCalendarIDRequired       = "calendar_id is required"
	ErrCalendarAccessDenied     = "you do not have access to this calendar"
	ErrPreconditionFailed       = "calendar event was changed by another client; reload and try again"
	ErrCalendarRequestFailed    = "calendar request failed"
	ErrRangeRequired            = "start and end are required"
	ErrInvalidDateTime          = "invalid date/time"
	ErrInvalidRange             = "end must be after start"
	ErrRangeTooLarge            = "calendar range is too large"
	ErrCalendarFileTooLarge     = "calendar file is too large"
	ErrUnableToReadCalendarFile = "unable to read calendar file"
)

func (e *Entity) respondError(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, calendarservice.ErrNotFound):
		return api.Error(c, fiber.StatusNotFound, err.Error())
	case errors.Is(err, calendarservice.ErrForbidden):
		return api.Error(c, fiber.StatusForbidden, ErrCalendarAccessDenied)
	case errors.Is(err, calendarservice.ErrPreconditionFailed):
		return api.Error(c, fiber.StatusPreconditionFailed, ErrPreconditionFailed)
	case errors.Is(err, calendarservice.ErrConflict), errors.Is(err, calendarservice.ErrUIDConflict):
		return api.Error(c, fiber.StatusConflict, err.Error())
	case errors.Is(err, calendarservice.ErrInvalidInput):
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	default:
		slog.Error("calendar request failed", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrCalendarRequestFailed)
	}
}
