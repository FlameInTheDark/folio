package calendar

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/gofiber/fiber/v3"
)

// ListEvents expands calendar events in a time range
// @ID listCalendarEvents
// @Summary      List calendar events
// @Description  Returns expanded event occurrences in a time range, including recurring instances and RECURRENCE-ID overrides.
// @Tags         calendar
// @Produce      json
// @Param        start         query     string  true   "Range start (RFC3339 or YYYY-MM-DD)"
// @Param        end           query     string  true   "Range end (RFC3339 or YYYY-MM-DD)"
// @Param        calendar_ids  query     string  false  "Comma-separated calendar IDs to filter"
// @Success      200           {object}  ResponseEvents
// @Failure      400           {object}  api.ApiErrorResponse
// @Failure      401           {object}  api.ApiErrorResponse
// @Failure      404           {object}  api.ApiErrorResponse
// @Failure      500           {object}  api.ApiErrorResponse
// @Router       /calendar/events [get]
func (e *Entity) ListEvents(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	start, err := parseRangeTime(c.Query("start"))
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	end, err := parseRangeTime(c.Query("end"))
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	if !end.After(start) {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidRange)
	}
	if end.Sub(start) > 400*24*time.Hour {
		return api.Error(c, fiber.StatusBadRequest, ErrRangeTooLarge)
	}
	calendarIDs, err := parseCalendarIDs(c.Query("calendar_ids"))
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	items, err := e.svc.ListOccurrences(c.Context(), auth.UserIDFrom(c), calendarIDs, start, end)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(ResponseEvents{Items: eventOccurrencesFromService(items)})
}

// CreateEvent creates a calendar event
// @ID createCalendarEvent
// @Summary      Create a calendar event
// @Description  Creates an event with optional all-day, timezone, recurrence, reminders, and categories.
// @Tags         calendar
// @Accept       json
// @Produce      json
// @Param        request  body      RequestEvent  true  "Event data"
// @Success      201      {object}  EventDetail
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      409      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendar/events [post]
func (e *Entity) CreateEvent(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	param := new(RequestEvent)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if param.CalendarID == 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrCalendarIDRequired)
	}
	item, err := e.svc.CreateEvent(c.Context(), auth.UserIDFrom(c), param.CalendarID, param.patch())
	if err != nil {
		return e.respondError(c, err)
	}
	e.notifyCalendarChange(c.Context(), auth.UserIDFrom(c), item.CalendarID, item.ID, item.Title, "created")
	return c.Status(fiber.StatusCreated).JSON(eventDetailFromService(item))
}

// GetEvent returns one calendar event
// @ID getCalendarEvent
// @Summary      Get a calendar event
// @Description  Returns the master event and its metadata.
// @Tags         calendar
// @Produce      json
// @Param        id   path      string  true  "Event ID"
// @Success      200  {object}  EventDetail
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /calendar/events/{id} [get]
func (e *Entity) GetEvent(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := eventIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	item, err := e.svc.GetEvent(c.Context(), auth.UserIDFrom(c), id)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(eventDetailFromService(item))
}

// UpdateEvent updates a calendar event
// @ID updateCalendarEvent
// @Summary      Update a calendar event
// @Description  Updates an event. For recurring events, use scope and recurrence_id to edit the series, one occurrence, or following occurrences.
// @Tags         calendar
// @Accept       json
// @Produce      json
// @Param        id       path      string        true  "Event ID"
// @Param        scope    query     string        false  "Recurrence scope"  Enums(series,occurrence,following)
// @Param        recurrence_id  query  string     false  "Occurrence recurrence ID"
// @Param        request  body      RequestEvent  true  "Event fields to update"
// @Success      200      {object}  EventDetail
// @Failure      400      {object}  api.ApiErrorResponse
// @Failure      401      {object}  api.ApiErrorResponse
// @Failure      403      {object}  api.ApiErrorResponse
// @Failure      404      {object}  api.ApiErrorResponse
// @Failure      409      {object}  api.ApiErrorResponse
// @Failure      412      {object}  api.ApiErrorResponse
// @Failure      500      {object}  api.ApiErrorResponse
// @Router       /calendar/events/{id} [patch]
func (e *Entity) UpdateEvent(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := eventIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	param := new(RequestEvent)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	patch := param.patch()
	if patch.Scope == "" {
		patch.Scope = c.Query("scope")
	}
	if patch.RecurrenceID == "" {
		patch.RecurrenceID = c.Query("recurrence_id")
	}
	item, err := e.svc.UpdateEvent(c.Context(), auth.UserIDFrom(c), id, patch)
	if err != nil {
		return e.respondError(c, err)
	}
	e.notifyCalendarChange(c.Context(), auth.UserIDFrom(c), item.CalendarID, item.ID, item.Title, "updated")
	return c.JSON(eventDetailFromService(item))
}

// DeleteEvent deletes a calendar event
// @ID deleteCalendarEvent
// @Summary      Delete a calendar event
// @Description  Deletes an event or recurring occurrence. Requires editor access.
// @Tags         calendar
// @Produce      json
// @Param        id            path   string  true   "Event ID"
// @Param        scope         query  string  false  "Recurrence scope"  Enums(series,occurrence,following)
// @Param        recurrence_id query  string  false  "Occurrence recurrence ID"
// @Success      204           "Event deleted"
// @Failure      400           {object}  api.ApiErrorResponse
// @Failure      401           {object}  api.ApiErrorResponse
// @Failure      403           {object}  api.ApiErrorResponse
// @Failure      404           {object}  api.ApiErrorResponse
// @Failure      500           {object}  api.ApiErrorResponse
// @Router       /calendar/events/{id} [delete]
func (e *Entity) DeleteEvent(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := eventIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	scope := c.Query("scope")
	if scope == "" {
		scope = "series"
	}
	detail, err := e.svc.GetEvent(c.Context(), auth.UserIDFrom(c), id)
	if err != nil {
		return e.respondError(c, err)
	}
	recurrenceID := c.Query("recurrence_id")
	if err := e.svc.DeleteEvent(c.Context(), auth.UserIDFrom(c), id, scope, recurrenceID); err != nil {
		return e.respondError(c, err)
	}
	e.notifyCalendarChange(c.Context(), auth.UserIDFrom(c), detail.CalendarID, detail.ID, detail.Title, "deleted")
	return c.SendStatus(fiber.StatusNoContent)
}

// DuplicateEvent creates a copy of a calendar event
// @ID duplicateCalendarEvent
// @Summary      Duplicate a calendar event
// @Description  Creates a copy of an event with a new UID and resource name.
// @Tags         calendar
// @Produce      json
// @Param        id   path      string  true  "Event ID"
// @Success      201  {object}  EventDetail
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /calendar/events/{id}/duplicate [post]
func (e *Entity) DuplicateEvent(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := eventIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	item, err := e.svc.DuplicateEvent(c.Context(), auth.UserIDFrom(c), id)
	if err != nil {
		return e.respondError(c, err)
	}
	e.notifyCalendarChange(c.Context(), auth.UserIDFrom(c), item.CalendarID, item.ID, item.Title, "created")
	return c.Status(fiber.StatusCreated).JSON(eventDetailFromService(item))
}

// ExportEvent exports an event as iCalendar
// @ID exportCalendarEvent
// @Summary      Export a calendar event
// @Description  Returns the event as an iCalendar (.ics) file.
// @Tags         calendar
// @Produce      text/calendar
// @Param        id   path  string  true  "Event ID"
// @Success      200  {string}  string  "iCalendar file"
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      403  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /calendar/events/{id}/ics [get]
func (e *Entity) ExportEvent(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	id, err := eventIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}
	file, err := e.svc.ExportEvent(c.Context(), auth.UserIDFrom(c), id)
	if err != nil {
		return e.respondError(c, err)
	}
	c.Set("Content-Type", "text/calendar; charset=utf-8")
	c.Set("Content-Disposition", `attachment; filename="`+file.Name+`"`)
	return c.Send(file.Data)
}

// ImportICS imports events from an iCalendar file
// @ID importCalendar
// @Summary      Import iCalendar data
// @Description  Imports VEVENT components from an iCalendar file into the selected calendar. Existing UIDs are skipped.
// @Tags         calendar
// @Accept       text/calendar
// @Produce      json
// @Param        calendar_id  query  string  true  "Target calendar ID"
// @Param        request      body   string  true  "iCalendar file"
// @Success      200          {object}  ImportResult
// @Failure      400          {object}  api.ApiErrorResponse
// @Failure      401          {object}  api.ApiErrorResponse
// @Failure      403          {object}  api.ApiErrorResponse
// @Failure      404          {object}  api.ApiErrorResponse
// @Failure      413          {object}  api.ApiErrorResponse
// @Failure      500          {object}  api.ApiErrorResponse
// @Router       /calendar/import [post]
func (e *Entity) ImportICS(c fiber.Ctx) error {
	if err := e.requireEnabled(c); err != nil {
		return err
	}
	calendarID, err := strconv.ParseInt(c.Query("calendar_id"), 10, 64)
	if err != nil || calendarID <= 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrCalendarIDRequired)
	}
	reader := c.Request().BodyStream()
	var data []byte
	if reader != nil {
		data, err = io.ReadAll(io.LimitReader(reader, 21<<20))
	} else {
		data = c.Body()
	}
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrUnableToReadCalendarFile)
	}
	if len(data) > 20<<20 {
		return api.Error(c, fiber.StatusRequestEntityTooLarge, ErrCalendarFileTooLarge)
	}
	result, err := e.svc.ImportICS(c.Context(), auth.UserIDFrom(c), calendarID, data)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(importResultFromService(result))
}

func parseRangeTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New(ErrRangeRequired)
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New(ErrInvalidDateTime)
}

func parseCalendarIDs(raw string) ([]int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var ids []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New(ErrInvalidCalendarID)
		}
		ids = append(ids, id)
	}
	return ids, nil
}
