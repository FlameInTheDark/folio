package calendar

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/gofiber/fiber/v3"
)

func (e *Entity) notifyCalendarChange(ctx context.Context, actorID, calendarID, eventID int64, title, action string) {
	if e.notifications == nil || calendarID == 0 {
		return
	}
	recipients, err := e.svc.NotificationRecipients(ctx, calendarID)
	if err != nil {
		slog.Warn("unable to load calendar recipients", slog.Int64("calendar_id", calendarID), slog.String("error", err.Error()))
		return
	}
	message := title + " was created"
	label := "Created"
	switch action {
	case "updated":
		message = title + " was updated"
		label = "Updated"
	case "deleted":
		message = title + " was deleted"
		label = "Deleted"
	}
	for _, userID := range recipients {
		if userID == actorID {
			continue
		}
		if _, _, err := e.notifications.Create(ctx, notifications.Input{
			UserID:   userID,
			Type:     "calendar_event_" + action,
			Category: "calendar_changes",
			Title:    message,
			Body:     label + " in a shared calendar",
			Data: notifications.TargetData("calendar_event", eventID, map[string]any{
				"calendar_id": strconv.FormatInt(calendarID, 10),
			}),
		}); err != nil {
			slog.Warn("unable to create calendar change notification", slog.Int64("user_id", userID), slog.Int64("event_id", eventID), slog.String("error", err.Error()))
		}
	}
}

func (e *Entity) notifyCalendarShared(ctx context.Context, actorID, calendarID, recipientID int64, calendarName, role string) {
	if e.notifications == nil || recipientID == 0 || recipientID == actorID {
		return
	}
	if calendarName == "" {
		calendarName = "a calendar"
	}
	if _, _, err := e.notifications.Create(ctx, notifications.Input{
		UserID:   recipientID,
		Type:     "calendar_shared",
		Category: "sharing",
		Title:    calendarName + " was shared with you",
		Body:     fmt.Sprintf("You have %s access", role),
		Data: notifications.TargetData("calendar", calendarID, map[string]any{
			"calendar_id": strconv.FormatInt(calendarID, 10),
		}),
	}); err != nil {
		slog.Warn("unable to create calendar share notification", slog.Int64("user_id", recipientID), slog.Int64("calendar_id", calendarID), slog.String("error", err.Error()))
	}
}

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

func (e *Entity) enabled(ctx context.Context) bool {
	if e.admin == nil {
		return false
	}
	settings, err := e.admin.GetSettings(ctx)
	if err != nil {
		return false
	}
	return settings.Calendar.Enabled
}

func (e *Entity) requireEnabled(c fiber.Ctx) error {
	if !e.enabled(c.Context()) {
		return api.Error(c, fiber.StatusNotFound, ErrCalendarDisabled)
	}
	return nil
}

func calendarIDParam(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New(ErrInvalidCalendarID)
	}
	return id, nil
}

func eventIDParam(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New(ErrInvalidEventID)
	}
	return id, nil
}

func shareIDParam(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("shareId"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New(ErrInvalidShareID)
	}
	return id, nil
}

// Status returns calendar availability and CalDAV connection details
// @ID getCalendarStatus
// @Summary      Get calendar status
// @Description  Reports whether Calendar and CalDAV are enabled and returns the public connection URLs.
// @Tags         calendar
// @Produce      json
// @Success      200  {object}  ResponseCalendarStatus
// @Failure      401  {object}  api.ApiErrorResponse
// @Router       /calendar/status [get]
func (e *Entity) Status(c fiber.Ctx) error {
	return c.JSON(ResponseCalendarStatus{
		Enabled:   e.enabled(c.Context()),
		CalDAVURL: e.baseURL + "/caldav/",
		BaseURL:   e.baseURL,
	})
}

// ListCalendars returns calendars visible to the current user
// @ID listCalendars
// @Summary      List calendars
// @Description  Returns calendars owned by or shared with the current user, including per-user visibility and color preferences.
// @Tags         calendar
// @Produce      json
// @Success      200  {object}  ResponseCalendars
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /calendars [get]
func (e *Entity) ListCalendars(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	items, err := e.svc.ListCalendars(c.Context(), auth.UserIDFrom(c))
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(ResponseCalendars{Items: calendarsFromService(items)})
}

// CreateCalendar creates a calendar
// @ID createCalendar
// @Summary      Create a calendar
// @Description  Creates a new calendar owned by the current user.
// @Tags         calendar
// @Accept       json
// @Produce      json
// @Param        request  body      RequestCalendar  true  "Calendar data"
// @Success      201      {object}  CalendarItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      409      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendars [post]
func (e *Entity) CreateCalendar(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	param := new(RequestCalendar)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if param.Name == nil {
		return api.Error(c, fiber.StatusBadRequest, ErrNameRequired)
	}
	description, color, timezone := "", "", "UTC"
	transparent := false
	if param.Description != nil {
		description = *param.Description
	}
	if param.Color != nil {
		color = *param.Color
	}
	if param.Timezone != nil {
		timezone = *param.Timezone
	}
	if param.Transparent != nil {
		transparent = *param.Transparent
	}
	item, err := e.svc.CreateCalendar(c.Context(), auth.UserIDFrom(c), *param.Name, description, color, timezone, transparent)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.Status(fiber.StatusCreated).JSON(calendarFromService(item))
}

// GetCalendar returns one calendar
// @ID getCalendar
// @Summary      Get a calendar
// @Description  Returns a calendar owned by or shared with the current user.
// @Tags         calendar
// @Produce      json
// @Param        id    path      string  true  "Calendar ID"
// @Success      200   {object}  CalendarItem
// @Failure      400   {object}  api.ApiErrorResponse
// @Failure      401   {object}  api.ApiErrorResponse
// @Failure      404   {object}  api.ApiErrorResponse
// @Failure      500   {object}  api.ApiErrorResponse
// @Router       /calendars/{id} [get]
func (e *Entity) GetCalendar(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	item, err := e.svc.GetCalendar(c.Context(), auth.UserIDFrom(c), id)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(calendarFromService(item))
}

// UpdateCalendar updates calendar metadata
// @ID updateCalendar
// @Summary      Update a calendar
// @Description  Updates calendar name, description, color, timezone, or free/busy transparency. Requires owner access.
// @Tags         calendar
// @Accept       json
// @Produce      json
// @Param        id       path      string           true  "Calendar ID"
// @Param        request  body      RequestCalendar  true  "Calendar fields to update"
// @Success      200      {object}  CalendarItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      409      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendars/{id} [patch]
func (e *Entity) UpdateCalendar(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	param := new(RequestCalendar)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	item, err := e.svc.UpdateCalendar(c.Context(), auth.UserIDFrom(c), id, calendarservice.CalendarUpdate{
		Name:        param.Name,
		Description: param.Description,
		Color:       param.Color,
		Timezone:    param.Timezone,
		Transparent: param.Transparent,
	})
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(calendarFromService(item))
}

// DeleteCalendar deletes a calendar
// @ID deleteCalendar
// @Summary      Delete a calendar
// @Description  Deletes a calendar and its events. Requires owner access; the default calendar cannot be removed.
// @Tags         calendar
// @Produce      json
// @Param        id   path  string  true  "Calendar ID"
// @Success      204  "Calendar deleted"
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /calendars/{id} [delete]
func (e *Entity) DeleteCalendar(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	if err := e.svc.DeleteCalendar(c.Context(), auth.UserIDFrom(c), id); err != nil {
		return e.respondError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// ShareCandidates finds users that can be added to a calendar share
// @ID listCalendarShareCandidates
// @Summary      Find users to share a calendar with
// @Description  Searches active users by name or email who do not already have access to the calendar.
// @Tags         calendar
// @Produce      json
// @Param        calendar_id  query     string  true   "Calendar ID"
// @Param        query        query     string  false  "Name or email search query"
// @Success      200          {object}  ResponseShareCandidates
// @Failure      400          {object}  api.ApiErrorResponse
// @Failure      401          {object}  api.ApiErrorResponse
// @Failure      403          {object}  api.ApiErrorResponse
// @Failure      500          {object}  api.ApiErrorResponse
// @Router       /calendars/share-candidates [get]
func (e *Entity) ShareCandidates(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := strconv.ParseInt(c.Query("calendar_id"), 10, 64)
	if err != nil || id <= 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrCalendarIDRequired)
	}
	items, err := e.svc.ShareCandidates(c.Context(), auth.UserIDFrom(c), id, c.Query("query"))
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(ResponseShareCandidates{Items: shareCandidatesFromService(items)})
}

// ListShares returns calendar shares
// @ID listCalendarShares
// @Summary      List calendar shares
// @Description  Returns the users and roles that have access to a calendar. Requires owner access.
// @Tags         calendar
// @Produce      json
// @Param        id   path      string  true  "Calendar ID"
// @Success      200  {object}  ResponseShares
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /calendars/{id}/shares [get]
func (e *Entity) ListShares(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	items, err := e.svc.ListShares(c.Context(), auth.UserIDFrom(c), id)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(ResponseShares{Items: sharesFromService(items)})
}

// CreateShare shares a calendar with a user
// @ID createCalendarShare
// @Summary      Share a calendar
// @Description  Grants another active user viewer or editor access to a calendar. Requires owner access.
// @Tags         calendar
// @Accept       json
// @Produce      json
// @Param        id       path      string        true  "Calendar ID"
// @Param        request  body      RequestShare  true  "User email and role"
// @Success      201      {object}  ShareItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      409      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendars/{id}/shares [post]
func (e *Entity) CreateShare(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	param := new(RequestShare)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	item, err := e.svc.ShareCalendar(c.Context(), auth.UserIDFrom(c), id, param.Email, param.Role)
	if err != nil {
		return e.respondError(c, err)
	}
	calendarName := ""
	if calendar, err := e.svc.GetCalendar(c.Context(), auth.UserIDFrom(c), id); err == nil {
		calendarName = calendar.Name
	}
	e.notifyCalendarShared(c.Context(), auth.UserIDFrom(c), id, item.UserID, calendarName, item.Role)
	return c.Status(fiber.StatusCreated).JSON(shareFromService(item))
}

// UpdateShare updates a calendar share role
// @ID updateCalendarShare
// @Summary      Update a calendar share
// @Description  Changes a shared user's role between viewer and editor. Requires owner access.
// @Tags         calendar
// @Accept       json
// @Produce      json
// @Param        id       path      string              true  "Calendar ID"
// @Param        shareId  path      string              true  "Share ID"
// @Param        request  body      RequestUpdateShare  true  "New role"
// @Success      200      {object}  ShareItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendars/{id}/shares/{shareId} [patch]
func (e *Entity) UpdateShare(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	shareID, err := shareIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	param := new(RequestUpdateShare)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	item, err := e.svc.UpdateShare(c.Context(), auth.UserIDFrom(c), id, shareID, param.Role)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(shareFromService(item))
}

// DeleteShare removes a calendar share
// @ID deleteCalendarShare
// @Summary      Remove a calendar share
// @Description  Revokes another user's access to a calendar. Requires owner access.
// @Tags         calendar
// @Produce      json
// @Param        id       path  string  true  "Calendar ID"
// @Param        shareId  path  string  true  "Share ID"
// @Success      204      "Share removed"
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendars/{id}/shares/{shareId} [delete]
func (e *Entity) DeleteShare(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	shareID, err := shareIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	if err := e.svc.RemoveShare(c.Context(), auth.UserIDFrom(c), id, shareID); err != nil {
		return e.respondError(c, err)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// UpdatePreference updates a user's calendar preferences
// @ID updateCalendarPreference
// @Summary      Update calendar preferences
// @Description  Updates per-user visibility, color override, and sidebar ordering for a calendar.
// @Tags         calendar
// @Accept       json
// @Produce      json
// @Param        id       path      string             true  "Calendar ID"
// @Param        request  body      RequestPreference  true  "Preference fields to update"
// @Success      200      {object}  CalendarItem
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendars/{id}/preferences [patch]
func (e *Entity) UpdatePreference(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	param := new(RequestPreference)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	item, err := e.svc.UpdatePreference(c.Context(), auth.UserIDFrom(c), id, calendarservice.CalendarPreferenceUpdate{
		Hidden:        param.Hidden,
		ColorOverride: param.ColorOverride,
		Position:      param.Position,
	})
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(calendarFromService(item))
}

// ExportCalendar exports a calendar as iCalendar
// @ID exportCalendar
// @Summary      Export a calendar
// @Description  Returns all events in the calendar as an iCalendar (.ics) file.
// @Tags         calendar
// @Produce      text/calendar
// @Param        id   path  string  true  "Calendar ID"
// @Success      200  {string}  string  "iCalendar file"
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /calendars/{id}/export [get]
func (e *Entity) ExportCalendar(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := calendarIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	file, err := e.svc.ExportCalendar(c.Context(), auth.UserIDFrom(c), id)
	if err != nil {
		return e.respondError(c, err)
	}
	c.Set("Content-Type", "text/calendar; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="`+file.Name+`"`)
	return c.Send(file.Data)
}
