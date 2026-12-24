package chatservice

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	"github.com/firebase/genkit/go/ai"
)

type listCalendarEventsInput struct {
	Start      string `json:"start,omitempty" jsonschema_description:"Optional range start as ISO 8601 date or date-time in the user's timezone. Defaults to now."`
	End        string `json:"end,omitempty" jsonschema_description:"Optional range end as ISO 8601 date or date-time in the user's timezone. Defaults to 30 days after start."`
	CalendarID string `json:"calendar_id,omitempty" jsonschema_description:"Optional calendar ID to restrict results to one calendar."`
	Limit      int    `json:"limit,omitempty" jsonschema_description:"Maximum number of events to return, 1 to 50. Default 20."`
}

type searchCalendarEventsInput struct {
	Query      string `json:"query" jsonschema_description:"Words to search for in event titles, descriptions, locations, URLs, or categories."`
	Start      string `json:"start,omitempty" jsonschema_description:"Optional range start as ISO 8601 date or date-time in the user's timezone. Defaults to 30 days ago."`
	End        string `json:"end,omitempty" jsonschema_description:"Optional range end as ISO 8601 date or date-time in the user's timezone. Defaults to 90 days from now."`
	CalendarID string `json:"calendar_id,omitempty" jsonschema_description:"Optional calendar ID to restrict results to one calendar."`
	Limit      int    `json:"limit,omitempty" jsonschema_description:"Maximum number of matching events to return, 1 to 30. Default 10."`
}

type getCalendarEventInput struct {
	EventID string `json:"event_id" jsonschema_description:"The event's numeric ID copied from a list or search result."`
}

type calendarReminderInput struct {
	MinutesBefore int `json:"minutes_before" jsonschema_description:"Minutes before the event start to show the reminder."`
}

type createCalendarEventInput struct {
	CalendarID   string                   `json:"calendar_id,omitempty" jsonschema_description:"Calendar ID to create the event in. Omit to use the default calendar."`
	Title        string                   `json:"title" jsonschema_description:"Event title."`
	Description  string                   `json:"description,omitempty" jsonschema_description:"Optional event description."`
	Location     string                   `json:"location,omitempty" jsonschema_description:"Optional event location."`
	URL          string                   `json:"url,omitempty" jsonschema_description:"Optional event URL."`
	Start        string                   `json:"start" jsonschema_description:"Start date/time as local YYYY-MM-DDTHH:MM or date YYYY-MM-DD for an all-day event, or an ISO 8601 date-time with offset."`
	End          string                   `json:"end,omitempty" jsonschema_description:"Optional end date/time in the same format as start. Defaults to one hour later for timed events or one day for all-day events."`
	Timezone     string                   `json:"timezone,omitempty" jsonschema_description:"Optional IANA timezone such as Europe/Berlin. Defaults to the user's timezone."`
	AllDay       bool                     `json:"all_day,omitempty" jsonschema_description:"Whether this is an all-day event."`
	Status       string                   `json:"status,omitempty" jsonschema_description:"Optional event status: CONFIRMED, TENTATIVE, or CANCELLED."`
	Transparency string                   `json:"transparency,omitempty" jsonschema_description:"Optional free/busy transparency: OPAQUE (busy) or TRANSPARENT (free)."`
	Visibility   string                   `json:"visibility,omitempty" jsonschema_description:"Optional visibility: PUBLIC or PRIVATE."`
	Categories   *[]string                `json:"categories,omitempty" jsonschema_description:"Optional list of category labels."`
	Reminders    *[]calendarReminderInput `json:"reminders,omitempty" jsonschema_description:"Optional reminder list, each with minutes_before."`
	RRule        string                   `json:"rrule,omitempty" jsonschema_description:"Optional iCalendar recurrence rule, for example FREQ=WEEKLY;BYDAY=MO,WE,FR."`
}

type updateCalendarEventInput struct {
	EventID      string                   `json:"event_id" jsonschema_description:"The event's numeric ID copied from a list or search result."`
	CalendarID   string                   `json:"calendar_id,omitempty" jsonschema_description:"Optional target calendar ID to move the event to another calendar."`
	Title        *string                  `json:"title,omitempty" jsonschema_description:"Optional new event title."`
	Description  *string                  `json:"description,omitempty" jsonschema_description:"Optional new event description."`
	Location     *string                  `json:"location,omitempty" jsonschema_description:"Optional new event location."`
	URL          *string                  `json:"url,omitempty" jsonschema_description:"Optional new event URL."`
	Start        *string                  `json:"start,omitempty" jsonschema_description:"Optional new start date/time as local YYYY-MM-DDTHH:MM or YYYY-MM-DD, or ISO 8601 with offset."`
	End          *string                  `json:"end,omitempty" jsonschema_description:"Optional new end date/time in the same format as start."`
	Timezone     *string                  `json:"timezone,omitempty" jsonschema_description:"Optional new IANA timezone."`
	AllDay       *bool                    `json:"all_day,omitempty" jsonschema_description:"Optional all-day flag."`
	Status       *string                  `json:"status,omitempty" jsonschema_description:"Optional event status: CONFIRMED, TENTATIVE, or CANCELLED."`
	Transparency *string                  `json:"transparency,omitempty" jsonschema_description:"Optional free/busy transparency: OPAQUE or TRANSPARENT."`
	Visibility   *string                  `json:"visibility,omitempty" jsonschema_description:"Optional visibility: PUBLIC or PRIVATE."`
	Categories   *[]string                `json:"categories,omitempty" jsonschema_description:"Optional replacement category list."`
	Reminders    *[]calendarReminderInput `json:"reminders,omitempty" jsonschema_description:"Optional replacement reminder list."`
	RRule        *string                  `json:"rrule,omitempty" jsonschema_description:"Optional replacement recurrence rule; empty string clears it."`
	Scope        string                   `json:"scope,omitempty" jsonschema_description:"For recurring events: series (default), occurrence, or following."`
	RecurrenceID string                   `json:"recurrence_id,omitempty" jsonschema_description:"Required for occurrence or following scope; copy from the occurrence's recurrence_id field."`
}

type deleteCalendarEventInput struct {
	EventID      string `json:"event_id" jsonschema_description:"The event's numeric ID copied from a list or search result."`
	Scope        string `json:"scope,omitempty" jsonschema_description:"For recurring events: series (default), occurrence, or following. Confirm the scope with the user first."`
	RecurrenceID string `json:"recurrence_id,omitempty" jsonschema_description:"Required for occurrence or following scope; copy from the occurrence's recurrence_id field."`
}

type duplicateCalendarEventInput struct {
	EventID string `json:"event_id" jsonschema_description:"The event's numeric ID copied from a list or search result."`
}

type createCalendarInput struct {
	Name        string `json:"name" jsonschema_description:"Calendar name."`
	Description string `json:"description,omitempty" jsonschema_description:"Optional calendar description."`
	Color       string `json:"color,omitempty" jsonschema_description:"Optional hex color such as #2563eb."`
	Timezone    string `json:"timezone,omitempty" jsonschema_description:"Optional IANA timezone such as Europe/Berlin. Defaults to the user's timezone."`
	Transparent bool   `json:"transparent,omitempty" jsonschema_description:"Whether events in this calendar are transparent for free/busy by default."`
}

type updateCalendarInput struct {
	CalendarID  string  `json:"calendar_id" jsonschema_description:"The calendar's numeric ID."`
	Name        *string `json:"name,omitempty" jsonschema_description:"Optional new calendar name."`
	Description *string `json:"description,omitempty" jsonschema_description:"Optional new calendar description."`
	Color       *string `json:"color,omitempty" jsonschema_description:"Optional new hex color such as #2563eb."`
	Timezone    *string `json:"timezone,omitempty" jsonschema_description:"Optional new IANA timezone."`
	Transparent *bool   `json:"transparent,omitempty" jsonschema_description:"Optional transparency default for free/busy."`
}

type deleteCalendarInput struct {
	CalendarID string `json:"calendar_id" jsonschema_description:"The calendar's numeric ID. Confirm deletion with the user first."`
}

type findFreeTimeInput struct {
	Start             string `json:"start,omitempty" jsonschema_description:"Optional range start as ISO 8601 date or date-time in the user's timezone. Defaults to now."`
	End               string `json:"end,omitempty" jsonschema_description:"Optional range end as ISO 8601 date or date-time in the user's timezone. Defaults to 7 days after start."`
	DurationMinutes   int    `json:"duration_minutes" jsonschema_description:"Required free time length in minutes, 1 to 1440."`
	CalendarID        string `json:"calendar_id,omitempty" jsonschema_description:"Optional calendar ID to check; omit to check all accessible calendars."`
	WorkingHoursStart string `json:"working_hours_start,omitempty" jsonschema_description:"Optional daily start time such as 09:00. Requires working_hours_end."`
	WorkingHoursEnd   string `json:"working_hours_end,omitempty" jsonschema_description:"Optional daily end time such as 18:00. Requires working_hours_start."`
	Limit             int    `json:"limit,omitempty" jsonschema_description:"Maximum number of free intervals to return, 1 to 10. Default 5."`
}

func (s *Service) calendarToolAvailable(ctx context.Context) error {
	if s.calendar == nil {
		return errors.New("calendar is not available")
	}
	if s.calendarOn != nil && !s.calendarOn(ctx) {
		return errors.New("calendar is disabled")
	}
	return nil
}

func calendarErrorMessage(err error) string {
	switch {
	case errors.Is(err, calendarservice.ErrNotFound):
		return "calendar or event not found"
	case errors.Is(err, calendarservice.ErrForbidden):
		return "permission denied for this calendar"
	case errors.Is(err, calendarservice.ErrPreconditionFailed):
		return "event was changed by another client; reload and try again"
	case errors.Is(err, calendarservice.ErrConflict), errors.Is(err, calendarservice.ErrUIDConflict):
		return "an event with that UID already exists"
	case errors.Is(err, calendarservice.ErrInvalidInput):
		return err.Error()
	default:
		return "calendar request failed"
	}
}

func (s *Service) calendarToolError(ctx context.Context, err error) error {
	return failTool(ctx, calendarErrorMessage(err))
}

func toolLocation(state *requestState) (*time.Location, string) {
	if state != nil && state.loc != nil {
		name := state.timezone
		if name == "" {
			name = state.loc.String()
		}
		return state.loc, name
	}
	return time.UTC, "UTC"
}

func parseCalendarToolTime(raw string, loc *time.Location, endOfDay bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errors.New("date/time is required")
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t.In(loc), nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"} {
		t, err := time.ParseInLocation(layout, raw, loc)
		if err != nil {
			continue
		}
		if layout == "2006-01-02" && endOfDay {
			t = t.AddDate(0, 0, 1)
		}
		return t, nil
	}
	return time.Time{}, errors.New("invalid date/time; use ISO 8601 with the user's timezone")
}

func optionalCalendarID(raw string) (*int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	id, err := parseToolID(raw)
	if err != nil {
		return nil, errors.New("invalid calendar ID")
	}
	return &id, nil
}

func (s *Service) calendarIDsForTool(ctx context.Context, state *requestState, raw string) ([]int64, error) {
	id, err := optionalCalendarID(raw)
	if err != nil {
		return nil, err
	}
	if id == nil {
		return nil, nil
	}
	if _, err := s.calendar.GetCalendar(ctx, state.userID, *id); err != nil {
		return nil, err
	}
	return []int64{*id}, nil
}

func reminderMaps(items []calendarservice.Reminder) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{"minutes_before": item.MinutesBefore})
	}
	return out
}

func remindersToService(items *[]calendarReminderInput) *[]calendarservice.Reminder {
	if items == nil {
		return nil
	}
	out := make([]calendarservice.Reminder, 0, len(*items))
	for _, item := range *items {
		out = append(out, calendarservice.Reminder{MinutesBefore: item.MinutesBefore})
	}
	return &out
}

func calendarToolMap(item calendarservice.Calendar) map[string]any {
	return map[string]any{
		"id":          strconv.FormatInt(item.ID, 10),
		"name":        item.Name,
		"description": item.Description,
		"color":       item.EffectiveColor,
		"timezone":    item.Timezone,
		"role":        string(item.Role),
		"is_owner":    item.IsOwner,
		"is_default":  item.IsDefault,
		"writable":    item.Role.CanWrite(),
		"hidden":      item.Hidden,
		"transparent": item.Transparent,
	}
}

func calendarEventLink(title string, id int64) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Calendar event"
	}
	title = strings.NewReplacer("\r", " ", "\n", " ", "[", "(", "]", ")").Replace(title)
	return fmt.Sprintf("[%s](folio://event/%d)", title, id)
}

func occurrenceMap(item calendarservice.Occurrence) map[string]any {
	categories := item.Categories
	if categories == nil {
		categories = []string{}
	}
	out := map[string]any{
		"id":             strconv.FormatInt(item.ID, 10),
		"event_link":     calendarEventLink(item.Title, item.ID),
		"calendar_id":    strconv.FormatInt(item.CalendarID, 10),
		"calendar_name":  item.CalendarName,
		"calendar_color": item.CalendarColor,
		"title":          item.Title,
		"description":    truncateRunes(item.Description, 800),
		"location":       item.Location,
		"url":            item.URL,
		"status":         item.Status,
		"transparency":   item.Transparency,
		"categories":     categories,
		"reminders":      reminderMaps(item.Reminders),
		"start":          item.Start,
		"end":            item.End,
		"all_day":        item.AllDay,
		"timezone":       item.Timezone,
		"recurring":      item.Recurring,
		"editable":       item.Editable,
	}
	if item.RecurrenceID != "" {
		out["recurrence_id"] = item.RecurrenceID
	}
	return out
}

func occurrenceMapsResultNote(items []map[string]any) string {
	if len(items) == 0 {
		return "Calendar events: none found."
	}
	parts := make([]string, 0, min(len(items), 12))
	for _, item := range items {
		if len(parts) >= 12 {
			break
		}
		id, _ := item["id"].(string)
		title, _ := item["title"].(string)
		start, _ := item["start"].(string)
		end, _ := item["end"].(string)
		calendarName, _ := item["calendar_name"].(string)
		part := fmt.Sprintf("id=%s title=%q start=%s end=%s calendar=%q", id, title, start, end, calendarName)
		if rid, _ := item["recurrence_id"].(string); rid != "" {
			part += " recurrence_id=" + rid
		}
		if recurring, _ := item["recurring"].(bool); recurring {
			part += " recurring=true"
		}
		parts = append(parts, part)
	}
	return truncateRunes("Calendar events: "+strings.Join(parts, "; "), 1400)
}

func (s *Service) eventDetailToolMap(ctx context.Context, state *requestState, item calendarservice.EventDetail) map[string]any {
	categories := item.Categories
	if categories == nil {
		categories = []string{}
	}
	out := map[string]any{
		"id":            strconv.FormatInt(item.ID, 10),
		"event_link":    calendarEventLink(item.Title, item.ID),
		"calendar_id":   strconv.FormatInt(item.CalendarID, 10),
		"resource_name": item.ResourceName,
		"uid":           item.UID,
		"etag":          item.ETag,
		"title":         item.Title,
		"description":   item.Description,
		"location":      item.Location,
		"url":           item.URL,
		"status":        item.Status,
		"transparency":  item.Transparency,
		"visibility":    item.Visibility,
		"categories":    categories,
		"reminders":     reminderMaps(item.Reminders),
		"start":         item.Start,
		"end":           item.End,
		"start_local":   item.StartLocal,
		"end_local":     item.EndLocal,
		"timezone":      item.Timezone,
		"all_day":       item.AllDay,
		"recurring":     item.Recurring,
		"rrule":         item.RRule,
		"updated_at":    item.UpdatedAt.Format(time.RFC3339),
	}
	calendarName := ""
	if cal, err := s.calendar.GetCalendar(ctx, state.userID, item.CalendarID); err == nil {
		calendarName = cal.Name
		out["calendar_name"] = cal.Name
		out["calendar_role"] = string(cal.Role)
		out["editable"] = cal.Role.CanWrite()
	}
	out["result_note"] = truncateRunes(fmt.Sprintf(
		"Calendar event: id=%d title=%q start=%s end=%s timezone=%s all_day=%t recurring=%t calendar=%q",
		item.ID, item.Title, item.Start, item.End, item.Timezone, item.AllDay, item.Recurring, calendarName,
	), 600)
	return out
}

func (s *Service) toolListCalendars(ctx *ai.ToolContext, _ emptyInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	if _, err := s.calendar.EnsureDefaultCalendar(ctx, state.userID); err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	items, err := s.calendar.ListCalendars(ctx, state.userID)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	mapped := make([]map[string]any, 0, len(items))
	noteParts := make([]string, 0, min(len(items), 12))
	for _, item := range items {
		mapped = append(mapped, calendarToolMap(item))
		if len(noteParts) < 12 {
			noteParts = append(noteParts, fmt.Sprintf("id=%d name=%q timezone=%s default=%t writable=%t", item.ID, item.Name, item.Timezone, item.IsDefault, item.Role.CanWrite()))
		}
	}
	return map[string]any{
		"items":       mapped,
		"count":       len(mapped),
		"result_note": truncateRunes("Calendars: "+strings.Join(noteParts, "; "), 800),
	}, nil
}

func (s *Service) toolListCalendarEvents(ctx *ai.ToolContext, input listCalendarEventsInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	loc, locName := toolLocation(state)
	now := time.Now().In(loc)
	start := now
	end := now.AddDate(0, 0, 30)
	if strings.TrimSpace(input.Start) != "" {
		start, err = parseCalendarToolTime(input.Start, loc, false)
		if err != nil {
			return nil, failTool(ctx, err.Error())
		}
		end = start.AddDate(0, 0, 30)
	}
	if strings.TrimSpace(input.End) != "" {
		end, err = parseCalendarToolTime(input.End, loc, true)
		if err != nil {
			return nil, failTool(ctx, err.Error())
		}
	}
	if !end.After(start) {
		return nil, failTool(ctx, "end must be after start")
	}
	if end.Sub(start) > 5*365*24*time.Hour {
		return nil, failTool(ctx, "date range is too large")
	}
	calendarIDs, err := s.calendarIDsForTool(ctx, state, input.CalendarID)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	items, err := s.calendar.ListOccurrences(ctx, state.userID, calendarIDs, start, end)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	mapped := make([]map[string]any, 0, min(len(items), limit))
	for i, item := range items {
		if i >= limit {
			break
		}
		mapped = append(mapped, occurrenceMap(item))
	}
	return map[string]any{
		"items":       mapped,
		"count":       len(mapped),
		"truncated":   len(items) > len(mapped),
		"start":       start.Format(time.RFC3339),
		"end":         end.Format(time.RFC3339),
		"timezone":    locName,
		"result_note": occurrenceMapsResultNote(mapped),
	}, nil
}

func matchCalendarQuery(item calendarservice.Occurrence, query string) bool {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return false
	}
	haystack := strings.ToLower(strings.Join([]string{
		item.Title, item.Description, item.Location, item.URL, item.CalendarName,
		strings.Join(item.Categories, " "),
	}, " "))
	for _, term := range terms {
		if !strings.Contains(haystack, term) {
			return false
		}
	}
	return true
}

func (s *Service) toolSearchCalendarEvents(ctx *ai.ToolContext, input searchCalendarEventsInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	query := strings.TrimSpace(input.Query)
	if query == "" {
		return nil, failTool(ctx, "query is required")
	}
	loc, locName := toolLocation(state)
	now := time.Now().In(loc)
	start := now.AddDate(0, 0, -30)
	end := now.AddDate(0, 0, 90)
	if strings.TrimSpace(input.End) != "" {
		end, err = parseCalendarToolTime(input.End, loc, true)
		if err != nil {
			return nil, failTool(ctx, err.Error())
		}
	}
	if strings.TrimSpace(input.Start) != "" {
		start, err = parseCalendarToolTime(input.Start, loc, false)
		if err != nil {
			return nil, failTool(ctx, err.Error())
		}
		if strings.TrimSpace(input.End) == "" {
			end = start.AddDate(0, 0, 90)
		}
	}
	if !end.After(start) {
		return nil, failTool(ctx, "end must be after start")
	}
	if end.Sub(start) > 5*365*24*time.Hour {
		return nil, failTool(ctx, "date range is too large")
	}
	calendarIDs, err := s.calendarIDsForTool(ctx, state, input.CalendarID)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	items, err := s.calendar.ListOccurrences(ctx, state.userID, calendarIDs, start, end)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 30 {
		limit = 30
	}
	mapped := make([]map[string]any, 0, min(len(items), limit))
	truncated := false
	for _, item := range items {
		if !matchCalendarQuery(item, query) {
			continue
		}
		if len(mapped) >= limit {
			truncated = true
			break
		}
		mapped = append(mapped, occurrenceMap(item))
	}
	return map[string]any{
		"items":       mapped,
		"count":       len(mapped),
		"truncated":   truncated,
		"query":       query,
		"start":       start.Format(time.RFC3339),
		"end":         end.Format(time.RFC3339),
		"timezone":    locName,
		"result_note": occurrenceMapsResultNote(mapped),
	}, nil
}

func (s *Service) toolGetCalendarEvent(ctx *ai.ToolContext, input getCalendarEventInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	id, err := parseToolID(input.EventID)
	if err != nil {
		return nil, failTool(ctx, "invalid event ID")
	}
	item, err := s.calendar.GetEvent(ctx, state.userID, id)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	return s.eventDetailToolMap(ctx, state, item), nil
}

func (s *Service) toolCreateCalendarEvent(ctx *ai.ToolContext, input createCalendarEventInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, failTool(ctx, "event title is required")
	}
	start := strings.TrimSpace(input.Start)
	if start == "" {
		return nil, failTool(ctx, "event start is required")
	}
	var calendarID int64
	if id, err := optionalCalendarID(input.CalendarID); err != nil {
		return nil, failTool(ctx, err.Error())
	} else if id != nil {
		calendarID = *id
	} else {
		cal, err := s.calendar.EnsureDefaultCalendar(ctx, state.userID)
		if err != nil {
			return nil, s.calendarToolError(ctx, err)
		}
		calendarID = cal.ID
	}
	patch := calendarservice.EventPatch{Title: &title, StartLocal: &start}
	if strings.TrimSpace(input.End) != "" {
		end := strings.TrimSpace(input.End)
		patch.EndLocal = &end
	}
	_, timezone := toolLocation(state)
	if strings.TrimSpace(input.Timezone) != "" {
		timezone = strings.TrimSpace(input.Timezone)
	}
	if timezone != "" {
		patch.Timezone = &timezone
	}
	if input.Description != "" {
		patch.Description = &input.Description
	}
	if input.Location != "" {
		patch.Location = &input.Location
	}
	if input.URL != "" {
		patch.URL = &input.URL
	}
	if input.Status != "" {
		patch.Status = &input.Status
	}
	if input.Transparency != "" {
		patch.Transparency = &input.Transparency
	}
	if input.Visibility != "" {
		patch.Visibility = &input.Visibility
	}
	if input.Categories != nil {
		patch.Categories = input.Categories
	}
	if input.Reminders != nil {
		patch.Reminders = remindersToService(input.Reminders)
	}
	if input.RRule != "" {
		patch.RRule = &input.RRule
	}
	allDay := input.AllDay
	patch.AllDay = &allDay
	item, err := s.calendar.CreateEvent(ctx, state.userID, calendarID, patch)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	return s.eventDetailToolMap(ctx, state, item), nil
}

func (s *Service) toolUpdateCalendarEvent(ctx *ai.ToolContext, input updateCalendarEventInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	eventID, err := parseToolID(input.EventID)
	if err != nil {
		return nil, failTool(ctx, "invalid event ID")
	}
	patch := calendarservice.EventPatch{
		Title:        input.Title,
		Description:  input.Description,
		Location:     input.Location,
		URL:          input.URL,
		Status:       input.Status,
		Transparency: input.Transparency,
		Visibility:   input.Visibility,
		Categories:   input.Categories,
		Reminders:    remindersToService(input.Reminders),
		StartLocal:   input.Start,
		EndLocal:     input.End,
		Timezone:     input.Timezone,
		AllDay:       input.AllDay,
		RRule:        input.RRule,
		Scope:        strings.ToLower(strings.TrimSpace(input.Scope)),
		RecurrenceID: strings.TrimSpace(input.RecurrenceID),
	}
	changed := input.Title != nil || input.Description != nil || input.Location != nil || input.URL != nil ||
		input.Status != nil || input.Transparency != nil || input.Visibility != nil || input.Categories != nil ||
		input.Reminders != nil || input.Start != nil || input.End != nil || input.Timezone != nil ||
		input.AllDay != nil || input.RRule != nil
	if strings.TrimSpace(input.CalendarID) != "" {
		id, err := parseToolID(input.CalendarID)
		if err != nil {
			return nil, failTool(ctx, "invalid calendar ID")
		}
		patch.CalendarID = &id
		changed = true
	}
	if !changed {
		return nil, failTool(ctx, "no changes were provided")
	}
	item, err := s.calendar.UpdateEvent(ctx, state.userID, eventID, patch)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	return s.eventDetailToolMap(ctx, state, item), nil
}

func (s *Service) toolDeleteCalendarEvent(ctx *ai.ToolContext, input deleteCalendarEventInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	eventID, err := parseToolID(input.EventID)
	if err != nil {
		return nil, failTool(ctx, "invalid event ID")
	}
	scope := strings.ToLower(strings.TrimSpace(input.Scope))
	if scope == "" {
		scope = "series"
	}
	if scope != "series" && scope != "occurrence" && scope != "following" {
		return nil, failTool(ctx, "invalid delete scope; use series, occurrence, or following")
	}
	recurrenceID := strings.TrimSpace(input.RecurrenceID)
	if scope != "series" && recurrenceID == "" {
		return nil, failTool(ctx, "recurrence_id is required for occurrence or following scope")
	}
	event, err := s.calendar.GetEvent(ctx, state.userID, eventID)
	if err != nil {
		if errors.Is(err, calendarservice.ErrNotFound) {
			return nil, failTool(ctx, "event not found; call search_calendar_events or list_calendar_events first and use the exact event_id from the result, never guess IDs")
		}
		return nil, s.calendarToolError(ctx, err)
	}
	cal, err := s.calendar.GetCalendar(ctx, state.userID, event.CalendarID)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	if !cal.Role.CanWrite() {
		return nil, failTool(ctx, "permission denied for this calendar")
	}
	confirmation := s.newConfirmation(state, pendingCalendarAction{
		Kind:         "delete_calendar_event",
		Action:       "Delete event",
		Title:        event.Title,
		Detail:       eventConfirmationDetail(event, cal, scope, recurrenceID),
		EventID:      event.ID,
		CalendarID:   cal.ID,
		Scope:        scope,
		RecurrenceID: recurrenceID,
	})
	return confirmationToolResult(confirmation), nil
}

func (s *Service) toolDuplicateCalendarEvent(ctx *ai.ToolContext, input duplicateCalendarEventInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	eventID, err := parseToolID(input.EventID)
	if err != nil {
		return nil, failTool(ctx, "invalid event ID")
	}
	item, err := s.calendar.DuplicateEvent(ctx, state.userID, eventID)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	return s.eventDetailToolMap(ctx, state, item), nil
}

func (s *Service) toolCreateCalendar(ctx *ai.ToolContext, input createCalendarInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	_, timezone := toolLocation(state)
	if strings.TrimSpace(input.Timezone) != "" {
		timezone = strings.TrimSpace(input.Timezone)
	}
	item, err := s.calendar.CreateCalendar(ctx, state.userID, input.Name, input.Description, input.Color, timezone, input.Transparent)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	return calendarToolMap(item), nil
}

func (s *Service) toolUpdateCalendar(ctx *ai.ToolContext, input updateCalendarInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	calendarID, err := parseToolID(input.CalendarID)
	if err != nil {
		return nil, failTool(ctx, "invalid calendar ID")
	}
	if input.Name == nil && input.Description == nil && input.Color == nil && input.Timezone == nil && input.Transparent == nil {
		return nil, failTool(ctx, "no changes were provided")
	}
	item, err := s.calendar.UpdateCalendar(ctx, state.userID, calendarID, calendarservice.CalendarUpdate{
		Name: input.Name, Description: input.Description, Color: input.Color, Timezone: input.Timezone, Transparent: input.Transparent,
	})
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	return calendarToolMap(item), nil
}

func (s *Service) toolDeleteCalendar(ctx *ai.ToolContext, input deleteCalendarInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	calendarID, err := parseToolID(input.CalendarID)
	if err != nil {
		return nil, failTool(ctx, "invalid calendar ID")
	}
	cal, err := s.calendar.GetCalendar(ctx, state.userID, calendarID)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	if !cal.Role.CanShare() {
		return nil, failTool(ctx, "permission denied; only the calendar owner can delete it")
	}
	confirmation := s.newConfirmation(state, pendingCalendarAction{
		Kind:       "delete_calendar",
		Action:     "Delete calendar",
		Title:      cal.Name,
		Detail:     "Deletes the calendar and all of its events.",
		CalendarID: cal.ID,
	})
	return confirmationToolResult(confirmation), nil
}

func eventConfirmationDetail(event calendarservice.EventDetail, cal calendarservice.Calendar, scope, recurrenceID string) string {
	start := strings.Replace(event.StartLocal, "T", " ", 1)
	when := start
	if event.AllDay {
		if event.EndLocal != "" && event.EndLocal != event.StartLocal {
			end := strings.Replace(event.EndLocal, "T", " ", 1)
			when = start + " – " + end
		}
	} else if event.EndLocal != "" {
		end := event.EndLocal
		if len(end) >= 16 && len(event.StartLocal) >= 10 && end[:10] == event.StartLocal[:10] {
			end = end[11:16]
		} else {
			end = strings.Replace(end, "T", " ", 1)
		}
		when = start + " – " + end
	}
	parts := []string{cal.Name, when, event.Timezone}
	if event.Recurring {
		switch scope {
		case "occurrence":
			parts = append(parts, "one occurrence")
		case "following":
			parts = append(parts, "this and following occurrences")
		default:
			parts = append(parts, "entire series")
		}
	}
	clean := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			clean = append(clean, strings.TrimSpace(part))
		}
	}
	return strings.Join(clean, " · ")
}

type calendarBusyInterval struct {
	Start time.Time
	End   time.Time
}

func mergeBusyIntervals(items []calendarBusyInterval) []calendarBusyInterval {
	if len(items) == 0 {
		return nil
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Start.Equal(items[j].Start) {
			return items[i].End.Before(items[j].End)
		}
		return items[i].Start.Before(items[j].Start)
	})
	merged := []calendarBusyInterval{items[0]}
	for _, item := range items[1:] {
		last := &merged[len(merged)-1]
		if !item.Start.After(last.End) {
			if item.End.After(last.End) {
				last.End = item.End
			}
			continue
		}
		merged = append(merged, item)
	}
	return merged
}

func parseOccurrenceTime(value string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t.In(loc), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", value, loc); err == nil {
		return t, nil
	}
	return time.Time{}, errors.New("invalid event time")
}

func parseClockMinutes(raw string) (int, error) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, errors.New("invalid time; use HH:MM")
	}
	hour, err1 := strconv.Atoi(parts[0])
	minute, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, errors.New("invalid time; use HH:MM")
	}
	return hour*60 + minute, nil
}

func calendarFreeWindows(rangeStart, rangeEnd time.Time, loc *time.Location, workingStart, workingEnd string, busy []calendarBusyInterval) []calendarBusyInterval {
	windows := []calendarBusyInterval{}
	if workingStart == "" && workingEnd == "" {
		windows = append(windows, calendarBusyInterval{Start: rangeStart, End: rangeEnd})
	} else {
		startMinutes, errStart := parseClockMinutes(workingStart)
		endMinutes, errEnd := parseClockMinutes(workingEnd)
		if errStart != nil || errEnd != nil || endMinutes <= startMinutes {
			return nil
		}
		local := rangeStart.In(loc)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
		for !day.After(rangeEnd) {
			wStart := time.Date(day.Year(), day.Month(), day.Day(), startMinutes/60, startMinutes%60, 0, 0, loc)
			wEnd := time.Date(day.Year(), day.Month(), day.Day(), endMinutes/60, endMinutes%60, 0, 0, loc)
			if wStart.Before(rangeStart) {
				wStart = rangeStart
			}
			if wEnd.After(rangeEnd) {
				wEnd = rangeEnd
			}
			if wEnd.After(wStart) {
				windows = append(windows, calendarBusyInterval{Start: wStart, End: wEnd})
			}
			day = day.AddDate(0, 0, 1)
		}
	}
	merged := mergeBusyIntervals(busy)
	free := make([]calendarBusyInterval, 0)
	for _, window := range windows {
		cursor := window.Start
		for _, item := range merged {
			if !item.End.After(cursor) {
				continue
			}
			if !item.Start.Before(window.End) {
				break
			}
			if item.Start.After(cursor) {
				free = append(free, calendarBusyInterval{Start: cursor, End: item.Start})
			}
			if item.End.After(cursor) {
				cursor = item.End
			}
			if !cursor.Before(window.End) {
				break
			}
		}
		if cursor.Before(window.End) {
			free = append(free, calendarBusyInterval{Start: cursor, End: window.End})
		}
	}
	return free
}

func (s *Service) toolFindFreeTime(ctx *ai.ToolContext, input findFreeTimeInput) (map[string]any, error) {
	state, err := toolState(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.calendarToolAvailable(ctx); err != nil {
		return nil, failTool(ctx, err.Error())
	}
	if input.DurationMinutes <= 0 || input.DurationMinutes > 1440 {
		return nil, failTool(ctx, "duration_minutes must be between 1 and 1440")
	}
	if (strings.TrimSpace(input.WorkingHoursStart) == "") != (strings.TrimSpace(input.WorkingHoursEnd) == "") {
		return nil, failTool(ctx, "provide both working_hours_start and working_hours_end, or neither")
	}
	loc, locName := toolLocation(state)
	now := time.Now().In(loc)
	start := now
	end := now.AddDate(0, 0, 7)
	if strings.TrimSpace(input.End) != "" {
		end, err = parseCalendarToolTime(input.End, loc, true)
		if err != nil {
			return nil, failTool(ctx, err.Error())
		}
	}
	if strings.TrimSpace(input.Start) != "" {
		start, err = parseCalendarToolTime(input.Start, loc, false)
		if err != nil {
			return nil, failTool(ctx, err.Error())
		}
		if strings.TrimSpace(input.End) == "" {
			end = start.AddDate(0, 0, 7)
		}
	}
	if !end.After(start) {
		return nil, failTool(ctx, "end must be after start")
	}
	if end.Sub(start) > 90*24*time.Hour {
		return nil, failTool(ctx, "free-time range must be 90 days or less")
	}
	calendarIDs, err := s.calendarIDsForTool(ctx, state, input.CalendarID)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	items, err := s.calendar.ListOccurrences(ctx, state.userID, calendarIDs, start, end)
	if err != nil {
		return nil, s.calendarToolError(ctx, err)
	}
	busy := make([]calendarBusyInterval, 0, len(items))
	for _, item := range items {
		if strings.EqualFold(item.Status, "CANCELLED") || strings.EqualFold(item.Transparency, "TRANSPARENT") {
			continue
		}
		itemStart, errStart := parseOccurrenceTime(item.Start, loc)
		itemEnd, errEnd := parseOccurrenceTime(item.End, loc)
		if errStart != nil || errEnd != nil || !itemEnd.After(itemStart) {
			continue
		}
		if itemStart.Before(start) {
			itemStart = start
		}
		if itemEnd.After(end) {
			itemEnd = end
		}
		if itemEnd.After(itemStart) {
			busy = append(busy, calendarBusyInterval{Start: itemStart, End: itemEnd})
		}
	}
	freeWindows := calendarFreeWindows(start, end, loc, strings.TrimSpace(input.WorkingHoursStart), strings.TrimSpace(input.WorkingHoursEnd), busy)
	duration := time.Duration(input.DurationMinutes) * time.Minute
	limit := input.Limit
	if limit <= 0 {
		limit = 5
	}
	if limit > 10 {
		limit = 10
	}
	slots := make([]map[string]any, 0, limit)
	for _, window := range freeWindows {
		if len(slots) >= limit {
			break
		}
		if window.End.Sub(window.Start) < duration {
			continue
		}
		slots = append(slots, map[string]any{
			"start":             window.Start.Format(time.RFC3339),
			"end":               window.End.Format(time.RFC3339),
			"start_local":       window.Start.In(loc).Format("2006-01-02T15:04"),
			"end_local":         window.End.In(loc).Format("2006-01-02T15:04"),
			"available_minutes": int(window.End.Sub(window.Start) / time.Minute),
			"timezone":          locName,
		})
	}
	return map[string]any{
		"slots":    slots,
		"count":    len(slots),
		"start":    start.Format(time.RFC3339),
		"end":      end.Format(time.RFC3339),
		"timezone": locName,
	}, nil
}

func (s *Service) resolveChatTimezone(ctx context.Context, uid int64, raw string) (string, *time.Location) {
	raw = strings.TrimSpace(raw)
	if raw != "" {
		if loc, err := time.LoadLocation(raw); err == nil {
			return loc.String(), loc
		}
	}
	if s.calendar != nil {
		if cal, err := s.calendar.EnsureDefaultCalendar(ctx, uid); err == nil && strings.TrimSpace(cal.Timezone) != "" {
			if loc, err := time.LoadLocation(cal.Timezone); err == nil {
				return cal.Timezone, loc
			}
			return cal.Timezone, time.UTC
		}
	}
	return "UTC", time.UTC
}
