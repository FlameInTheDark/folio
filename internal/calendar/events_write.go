package calendar

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/userprefs"
	"github.com/emersion/go-ical"
	"github.com/google/uuid"
)

func normalizeEventField(value, fallback string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return fallback
	}
	return value
}

func applyEventFields(event *ical.Component, patch EventPatch, loc *time.Location, start, end time.Time, allDay bool, titleFallback string) error {
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return fmt.Errorf("%w: event title is required", ErrInvalidInput)
		}
		event.Props.SetText(ical.PropSummary, title)
	} else if event.Props.Get(ical.PropSummary) == nil {
		if titleFallback == "" {
			return fmt.Errorf("%w: event title is required", ErrInvalidInput)
		}
		event.Props.SetText(ical.PropSummary, titleFallback)
	}
	setOptionalText := func(propName string, value *string, trim bool) {
		if value == nil {
			return
		}
		v := *value
		if trim {
			v = strings.TrimSpace(v)
		} else {
			v = strings.TrimSpace(v)
		}
		if v == "" {
			event.Props.Del(propName)
			return
		}
		event.Props.SetText(propName, v)
	}
	setOptionalText(ical.PropDescription, patch.Description, false)
	setOptionalText(ical.PropLocation, patch.Location, true)
	if patch.URL != nil {
		value := strings.TrimSpace(*patch.URL)
		if value == "" {
			event.Props.Del(ical.PropURL)
		} else {
			prop := ical.NewProp(ical.PropURL)
			prop.Value = value
			prop.SetValueType(ical.ValueURI)
			event.Props.Set(prop)
		}
	}
	if patch.Status != nil {
		status := normalizeEventField(*patch.Status, string(ical.EventConfirmed))
		if status != string(ical.EventConfirmed) && status != string(ical.EventTentative) && status != string(ical.EventCancelled) {
			return fmt.Errorf("%w: invalid event status", ErrInvalidInput)
		}
		event.Props.SetText(ical.PropStatus, status)
	}
	if patch.Transparency != nil {
		transp := normalizeEventField(*patch.Transparency, "OPAQUE")
		if transp != "OPAQUE" && transp != "TRANSPARENT" {
			return fmt.Errorf("%w: invalid transparency", ErrInvalidInput)
		}
		event.Props.SetText(ical.PropTransparency, transp)
	}
	if patch.Visibility != nil {
		visibility := normalizeEventField(*patch.Visibility, "PUBLIC")
		if visibility != "PUBLIC" && visibility != "PRIVATE" && visibility != "CONFIDENTIAL" {
			return fmt.Errorf("%w: invalid visibility", ErrInvalidInput)
		}
		if visibility == "CONFIDENTIAL" {
			visibility = "PRIVATE"
		}
		event.Props.SetText(ical.PropClass, visibility)
	}
	if patch.Categories != nil {
		event.Props.Del(ical.PropCategories)
		cleaned := make([]string, 0, len(*patch.Categories))
		for _, category := range *patch.Categories {
			category = strings.TrimSpace(category)
			if category != "" {
				cleaned = append(cleaned, category)
			}
		}
		if len(cleaned) > 0 {
			prop := ical.NewProp(ical.PropCategories)
			prop.SetTextList(cleaned)
			event.Props.Set(prop)
		}
	}
	if patch.Reminders != nil {
		children := event.Children[:0]
		for _, child := range event.Children {
			if child.Name != ical.CompAlarm {
				children = append(children, child)
			}
		}
		event.Children = children
		title := propText(event.Props, ical.PropSummary)
		if title == "" {
			title = "Reminder"
		}
		for _, reminder := range *patch.Reminders {
			if reminder.MinutesBefore < 0 {
				reminder.MinutesBefore = 0
			}
			alarm := ical.NewComponent(ical.CompAlarm)
			alarm.Props.SetText(ical.PropAction, "DISPLAY")
			alarm.Props.SetText(ical.PropDescription, title)
			trigger := ical.NewProp(ical.PropTrigger)
			trigger.Value = formatReminderTrigger(reminder.MinutesBefore)
			trigger.SetValueType(ical.ValueDuration)
			alarm.Props.Set(trigger)
			event.Children = append(event.Children, alarm)
		}
	}
	if patch.RRule != nil {
		rule := strings.TrimSpace(strings.TrimPrefix(*patch.RRule, "RRULE:"))
		if rule == "" {
			event.Props.Del(ical.PropRecurrenceRule)
		} else {
			if err := validateRRuleValue(rule); err != nil {
				return fmt.Errorf("%w: %v", ErrInvalidInput, err)
			}
			prop := ical.NewProp(ical.PropRecurrenceRule)
			prop.Value = rule
			prop.SetValueType(ical.ValueRecurrence)
			event.Props.Set(prop)
		}
	}
	setEventDateProp(event, ical.PropDateTimeStart, start, allDay, loc)
	setEventDateProp(event, ical.PropDateTimeEnd, end, allDay, loc)
	return nil
}

func setEventDateProp(event *ical.Component, name string, t time.Time, allDay bool, loc *time.Location) {
	prop := ical.NewProp(name)
	if allDay {
		prop.SetDate(t)
		event.Props.Set(prop)
		return
	}
	if loc == nil {
		loc = time.UTC
	}
	t = t.In(loc)
	if loc == time.UTC {
		prop.SetDateTime(t.UTC())
	} else {
		prop.SetDateTime(t)
	}
	event.Props.Set(prop)
}

func (s *Service) resolveEventTimes(patch EventPatch, baseStart, baseEnd time.Time, baseAllDay bool, baseLoc *time.Location, loc *time.Location, allDay bool, create bool) (time.Time, time.Time, error) {
	startInput := ""
	if patch.StartLocal != nil {
		startInput = *patch.StartLocal
	} else if patch.Start != nil {
		startInput = *patch.Start
	}
	endInput := ""
	if patch.EndLocal != nil {
		endInput = *patch.EndLocal
	} else if patch.End != nil {
		endInput = *patch.End
	}
	var start, end time.Time
	var err error
	if startInput != "" {
		start, err = parseLocalDateTime(startInput, allDay, loc)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	} else if create {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: event start is required", ErrInvalidInput)
	} else {
		if allDay == baseAllDay {
			start = baseStart.In(loc)
		} else if allDay {
			start = time.Date(baseStart.Year(), baseStart.Month(), baseStart.Day(), 0, 0, 0, 0, loc)
		} else {
			start = baseStart.In(loc)
		}
	}
	if endInput != "" {
		end, err = parseLocalDateTime(endInput, allDay, loc)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	} else if create {
		if allDay {
			end = start.AddDate(0, 0, 1)
		} else {
			end = start.Add(time.Hour)
		}
	} else {
		if allDay && baseAllDay {
			days := daysBetween(baseStart.In(baseLoc), baseEnd.In(baseLoc))
			if days < 1 {
				days = 1
			}
			end = start.AddDate(0, 0, days)
		} else if allDay {
			end = start.AddDate(0, 0, 1)
		} else if baseAllDay {
			end = start.Add(time.Hour)
		} else {
			duration := baseEnd.Sub(baseStart)
			if duration <= 0 {
				duration = time.Hour
			}
			end = start.Add(duration)
		}
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: event end must be after start", ErrInvalidInput)
	}
	return start, end, nil
}

func (s *Service) CreateEvent(ctx context.Context, userID, calendarID int64, patch EventPatch) (EventDetail, error) {
	cal, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return EventDetail{}, err
	}
	if !cal.Role.CanWrite() {
		return EventDetail{}, ErrForbidden
	}
	if patch.Title == nil || strings.TrimSpace(*patch.Title) == "" {
		return EventDetail{}, fmt.Errorf("%w: event title is required", ErrInvalidInput)
	}
	tzInput := cal.Timezone
	if patch.Timezone != nil {
		tzInput = *patch.Timezone
	}
	tz, loc, err := validateTimezone(tzInput)
	if err != nil {
		return EventDetail{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	allDay := patch.AllDay != nil && *patch.AllDay
	start, end, err := s.resolveEventTimes(patch, time.Time{}, time.Time{}, false, loc, loc, allDay, true)
	if err != nil {
		return EventDetail{}, err
	}
	if patch.Reminders == nil {
		patch.Reminders = s.defaultReminders(ctx, userID, allDay)
	}
	now := time.Now().UTC()
	uid := uuid.NewString()
	calData := ical.NewCalendar()
	calData.Props.SetText(ical.PropProductID, prodID)
	calData.Props.SetText(ical.PropVersion, "2.0")
	calData.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
	event := ical.NewEvent()
	event.Props.SetText(ical.PropUID, uid)
	event.Props.SetDateTime(ical.PropDateTimeStamp, now)
	event.Props.SetDateTime(ical.PropCreated, now)
	event.Props.SetDateTime(ical.PropLastModified, now)
	event.Props.SetText(ical.PropSequence, "0")
	if err := applyEventFields(event.Component, patch, loc, start, end, allDay, strings.TrimSpace(*patch.Title)); err != nil {
		return EventDetail{}, err
	}
	if patch.Status == nil {
		event.Props.SetText(ical.PropStatus, string(ical.EventConfirmed))
	}
	if patch.Transparency == nil {
		event.Props.SetText(ical.PropTransparency, "OPAQUE")
	}
	if patch.Visibility == nil {
		event.Props.SetText(ical.PropClass, "PUBLIC")
	}
	calData.Children = append(calData.Children, event.Component)
	data, err := encodeCalendarData(calData)
	if err != nil {
		return EventDetail{}, err
	}
	resourceName := safeResourceName(uid)
	saved, _, err := s.PutObject(ctx, userID, calendarID, resourceName, data, "", false)
	if err != nil {
		return EventDetail{}, err
	}
	// Ensure the event's timezone is retained even for UTC/calendar defaults.
	_ = tz
	return s.eventDetailFor(ctx, userID, saved.ID)
}

func (s *Service) defaultReminders(ctx context.Context, userID int64, allDay bool) *[]Reminder {
	prefs := userprefs.Defaults()
	if s.prefs != nil {
		prefs = s.prefs.Parsed(ctx, userID)
	} else if s.settings != nil {
		if row, err := s.settings.GetUserSettings(ctx, userID); err == nil {
			prefs = userprefs.Parse(row.Settings)
		}
	}
	values := prefs.Calendar.DefaultTimedReminders
	if allDay {
		values = prefs.Calendar.DefaultAllDayReminders
	}
	reminders := make([]Reminder, 0, len(values))
	for _, minutes := range values {
		if minutes >= 0 {
			reminders = append(reminders, Reminder{MinutesBefore: minutes})
		}
	}
	return &reminders
}

func (s *Service) eventDetailFor(ctx context.Context, userID, eventID int64) (EventDetail, error) {
	obj, err := s.GetObjectByID(ctx, eventID)
	if err != nil {
		return EventDetail{}, err
	}
	cal, err := s.calendarAccess(ctx, userID, obj.CalendarID)
	if err != nil {
		return EventDetail{}, err
	}
	return eventDetailFromObject(obj, cal)
}

func safeResourceName(uid string) string {
	var b strings.Builder
	for _, r := range uid {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return uuid.NewString() + ".ics"
	}
	if !strings.HasSuffix(strings.ToLower(b.String()), ".ics") {
		b.WriteString(".ics")
	}
	return b.String()
}

func (s *Service) UpdateEvent(ctx context.Context, userID, eventID int64, patch EventPatch) (EventDetail, error) {
	obj, err := s.GetObjectByID(ctx, eventID)
	if err != nil {
		return EventDetail{}, err
	}
	cal, err := s.calendarAccess(ctx, userID, obj.CalendarID)
	if err != nil {
		return EventDetail{}, err
	}
	if !cal.Role.CanWrite() {
		return EventDetail{}, ErrForbidden
	}
	parsed, err := parseCalendarData([]byte(obj.ICal))
	if err != nil {
		return EventDetail{}, err
	}
	master, overrides := masterAndOverrides(eventComponents(parsed))
	if master == nil {
		return EventDetail{}, ErrNotFound
	}
	scope := strings.ToLower(strings.TrimSpace(patch.Scope))
	if scope == "" {
		scope = "series"
	}
	if scope == "occurrence" || scope == "following" {
		if strings.TrimSpace(patch.RecurrenceID) == "" {
			return EventDetail{}, fmt.Errorf("%w: recurrence_id is required", ErrInvalidInput)
		}
	}
	baseTZ := eventTimezone(master, cal.Timezone)
	targetTZ := baseTZ
	if patch.Timezone != nil {
		targetTZ, _, err = validateTimezone(*patch.Timezone)
		if err != nil {
			return EventDetail{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
	}
	targetLoc := locationFor(targetTZ)
	baseLoc := locationFor(baseTZ)
	baseProj, err := eventProjection(master, baseTZ)
	if err != nil {
		return EventDetail{}, err
	}
	baseProj.Recurring = obj.Recurring
	allDay := baseProj.AllDay
	if patch.AllDay != nil {
		allDay = *patch.AllDay
	}
	originalCalendarID := cal.ID
	targetCalendarID := cal.ID
	calTZ := cal.Timezone
	if patch.CalendarID != nil && *patch.CalendarID != 0 && *patch.CalendarID != originalCalendarID {
		targetCal, err := s.calendarAccess(ctx, userID, *patch.CalendarID)
		if err != nil {
			return EventDetail{}, err
		}
		if !targetCal.Role.CanWrite() {
			return EventDetail{}, ErrForbidden
		}
		targetCalendarID = targetCal.ID
		calTZ = targetCal.Timezone
	}
	_ = calTZ
	switch scope {
	case "series":
		start, end, err := s.resolveEventTimes(patch, baseProj.Start, baseProj.End, baseProj.AllDay, baseLoc, targetLoc, allDay, false)
		if err != nil {
			return EventDetail{}, err
		}
		if err := applyEventFields(master, patch, targetLoc, start, end, allDay, ""); err != nil {
			return EventDetail{}, err
		}
		master.Props.SetDateTime(ical.PropLastModified, time.Now().UTC())
		master.Props.SetText(ical.PropSequence, nextSequence(propText(master.Props, ical.PropSequence)))
	case "occurrence":
		rid, err := parseRecurrenceID(patch.RecurrenceID, baseProj.AllDay, baseLoc)
		if err != nil {
			return EventDetail{}, fmt.Errorf("%w: invalid recurrence_id", ErrInvalidInput)
		}
		override := findOverride(overrides, rid, baseLoc)
		if override == nil {
			override = cloneComponent(master)
			override.Props.Del(ical.PropRecurrenceRule)
			override.Props.Del(ical.PropRecurrenceDates)
			override.Props.Del(ical.PropExceptionDates)
			override.Props.Del(ical.PropDateTimeEnd)
			setRecurrenceIDProp(override, rid, baseProj.AllDay, baseLoc)
			parsed.Children = append(parsed.Children, override)
		}
		overrideTZ := eventTimezone(override, baseTZ)
		if patch.Timezone != nil {
			overrideTZ = targetTZ
		}
		overrideLoc := locationFor(overrideTZ)
		overrideProj, err := eventProjection(override, overrideTZ)
		if err != nil {
			return EventDetail{}, err
		}
		overrideAllDay := overrideProj.AllDay
		if patch.AllDay != nil {
			overrideAllDay = *patch.AllDay
		}
		start, end, err := s.resolveEventTimes(patch, overrideProj.Start, overrideProj.End, overrideProj.AllDay, overrideLoc, overrideLoc, overrideAllDay, false)
		if err != nil {
			return EventDetail{}, err
		}
		if err := applyEventFields(override, patch, overrideLoc, start, end, overrideAllDay, ""); err != nil {
			return EventDetail{}, err
		}
		// A single-instance override must never carry its own recurrence rule.
		override.Props.Del(ical.PropRecurrenceRule)
		override.Props.Del(ical.PropRecurrenceDates)
		override.Props.Del(ical.PropExceptionDates)
		override.Props.SetDateTime(ical.PropLastModified, time.Now().UTC())
		override.Props.SetText(ical.PropSequence, nextSequence(propText(override.Props, ical.PropSequence)))
	case "following":
		rid, err := parseRecurrenceID(patch.RecurrenceID, baseProj.AllDay, baseLoc)
		if err != nil {
			return EventDetail{}, fmt.Errorf("%w: invalid recurrence_id", ErrInvalidInput)
		}
		oldRRule, err := remainingRule(master, rid, baseLoc, baseProj.Start)
		if err != nil {
			return EventDetail{}, err
		}
		// Truncate the old series just before this occurrence.
		if !rid.After(baseProj.Start) {
			// If this is the first occurrence, update the whole series instead.
			seriesPatch := patch
			seriesPatch.Scope = "series"
			seriesPatch.RecurrenceID = ""
			return s.UpdateEvent(ctx, userID, eventID, seriesPatch)
		}
		if err := truncateSeriesBefore(master, rid, baseProj.AllDay, baseLoc); err != nil {
			return EventDetail{}, err
		}
		removeOverridesFrom(parsed, rid, baseLoc)
		encodeOld, err := encodeCalendarData(parsed)
		if err != nil {
			return EventDetail{}, err
		}
		if _, _, err := s.PutObject(ctx, userID, originalCalendarID, obj.ResourceName, encodeOld, "", false); err != nil {
			return EventDetail{}, err
		}
		// Create the new series starting from this occurrence.
		newEvent := cloneComponent(master)
		oldUID := propText(newEvent.Props, ical.PropUID)
		newEvent.Props.SetText(ical.PropUID, uuid.NewString())
		newEvent.Props.Del(ical.PropDateTimeEnd)
		start, end, err := s.resolveEventTimes(patch, rid.In(baseLoc), rid.In(baseLoc).Add(baseProj.End.Sub(baseProj.Start)), baseProj.AllDay, baseLoc, targetLoc, allDay, false)
		if err != nil {
			start = rid.In(targetLoc)
			end = start.Add(baseProj.End.Sub(baseProj.Start))
			if allDay {
				end = start.AddDate(0, 0, 1)
			}
		}
		if patch.RRule == nil && oldRRule != "" {
			prop := ical.NewProp(ical.PropRecurrenceRule)
			prop.Value = oldRRule
			prop.SetValueType(ical.ValueRecurrence)
			newEvent.Props.Set(prop)
		}
		if err := applyEventFields(newEvent, patch, targetLoc, start, end, allDay, ""); err != nil {
			return EventDetail{}, err
		}
		newEvent.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
		newEvent.Props.SetDateTime(ical.PropLastModified, time.Now().UTC())
		newCal := ical.NewCalendar()
		newCal.Props.SetText(ical.PropProductID, prodID)
		newCal.Props.SetText(ical.PropVersion, "2.0")
		newCal.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
		newCal.Children = append(newCal.Children, newEvent)
		// Carry over VTIMEZONE definitions from the old object.
		for _, child := range parsed.Children {
			if child.Name == ical.CompTimezone {
				newCal.Children = append([]*ical.Component{cloneComponent(child)}, newCal.Children...)
			}
		}
		data, err := encodeCalendarData(newCal)
		if err != nil {
			return EventDetail{}, err
		}
		newUID := propText(newEvent.Props, ical.PropUID)
		_ = oldUID
		saved, _, err := s.PutObject(ctx, userID, targetCalendarID, safeResourceName(newUID), data, "", false)
		if err != nil {
			return EventDetail{}, err
		}
		return s.eventDetailFor(ctx, userID, saved.ID)
	default:
		return EventDetail{}, fmt.Errorf("%w: invalid update scope", ErrInvalidInput)
	}
	data, err := encodeCalendarData(parsed)
	if err != nil {
		return EventDetail{}, err
	}
	if targetCalendarID != originalCalendarID {
		// Move the event to another calendar.
		if _, _, err := s.PutObject(ctx, userID, targetCalendarID, obj.ResourceName, data, "", false); err != nil {
			return EventDetail{}, err
		}
		if err := s.DeleteObject(ctx, userID, originalCalendarID, obj.ResourceName, ""); err != nil {
			return EventDetail{}, err
		}
		moved, err := s.GetObjectByResource(ctx, targetCalendarID, obj.ResourceName)
		if err != nil {
			return EventDetail{}, err
		}
		return s.eventDetailFor(ctx, userID, moved.ID)
	}
	saved, _, err := s.PutObject(ctx, userID, originalCalendarID, obj.ResourceName, data, "", false)
	if err != nil {
		return EventDetail{}, err
	}
	return s.eventDetailFor(ctx, userID, saved.ID)
}

func nextSequence(current string) string {
	n, _ := strconv.Atoi(strings.TrimSpace(current))
	if n < 0 {
		n = 0
	}
	return strconv.Itoa(n + 1)
}

func parseRecurrenceID(value string, allDay bool, loc *time.Location) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, fmt.Errorf("recurrence_id is empty")
	}
	if allDay {
		if len(value) >= 10 {
			if t, err := time.ParseInLocation("2006-01-02", value[:10], loc); err == nil {
				return t, nil
			}
		}
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, value, loc); err == nil {
			if allDay {
				return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc), nil
			}
			return t.In(loc), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid recurrence_id %q", value)
}

func setRecurrenceIDProp(event *ical.Component, rid time.Time, allDay bool, loc *time.Location) {
	setEventDateProp(event, ical.PropRecurrenceID, rid, allDay, loc)
}

func findOverride(overrides []*ical.Component, rid time.Time, loc *time.Location) *ical.Component {
	key := recurrenceKey(rid)
	for _, override := range overrides {
		value, _, err := parseOverrideID(override, loc)
		if err != nil {
			continue
		}
		if recurrenceKey(value) == key {
			return override
		}
	}
	return nil
}

func truncateSeriesBefore(master *ical.Component, rid time.Time, allDay bool, loc *time.Location) error {
	prop := master.Props.Get(ical.PropRecurrenceRule)
	if prop == nil {
		return nil
	}
	rule := strings.TrimSpace(strings.TrimPrefix(prop.Value, "RRULE:"))
	if rule == "" {
		return nil
	}
	until := rid.Add(-time.Second)
	if allDay {
		until = time.Date(rid.Year(), rid.Month(), rid.Day(), 0, 0, 0, 0, loc).Add(-time.Second)
	}
	parts := strings.Split(rule, ";")
	filtered := make([]string, 0, len(parts)+1)
	for _, part := range parts {
		if strings.HasPrefix(strings.ToUpper(part), "UNTIL=") || strings.HasPrefix(strings.ToUpper(part), "COUNT=") {
			continue
		}
		filtered = append(filtered, part)
	}
	if allDay {
		filtered = append(filtered, "UNTIL="+until.Format("20060102"))
	} else {
		filtered = append(filtered, "UNTIL="+until.UTC().Format("20060102T150405Z"))
	}
	prop.Value = strings.Join(filtered, ";")
	return nil
}

func removeOverridesFrom(cal *ical.Calendar, rid time.Time, loc *time.Location) {
	key := recurrenceKey(rid)
	children := cal.Children[:0]
	for _, child := range cal.Children {
		if child.Name == ical.CompEvent && child.Props.Get(ical.PropRecurrenceID) != nil {
			value, _, err := parseOverrideID(child, loc)
			if err == nil && recurrenceKey(value) >= key {
				continue
			}
		}
		children = append(children, child)
	}
	cal.Children = children
}

func (s *Service) DeleteEvent(ctx context.Context, userID, eventID int64, scope, recurrenceID string) error {
	obj, err := s.GetObjectByID(ctx, eventID)
	if err != nil {
		return err
	}
	cal, err := s.calendarAccess(ctx, userID, obj.CalendarID)
	if err != nil {
		return err
	}
	if !cal.Role.CanWrite() {
		return ErrForbidden
	}
	scope = strings.ToLower(strings.TrimSpace(scope))
	if scope == "" {
		scope = "series"
	}
	if scope == "series" {
		return s.DeleteObject(ctx, userID, obj.CalendarID, obj.ResourceName, "")
	}
	if scope != "occurrence" && scope != "following" {
		return fmt.Errorf("%w: invalid delete scope", ErrInvalidInput)
	}
	parsed, err := parseCalendarData([]byte(obj.ICal))
	if err != nil {
		return err
	}
	master, overrides := masterAndOverrides(eventComponents(parsed))
	if master == nil {
		return ErrNotFound
	}
	baseProj, err := eventProjection(master, eventTimezone(master, cal.Timezone))
	if err != nil {
		return err
	}
	baseTZ := eventTimezone(master, cal.Timezone)
	loc := locationFor(baseTZ)
	rid, err := parseRecurrenceID(recurrenceID, baseProj.AllDay, loc)
	if err != nil {
		return fmt.Errorf("%w: invalid recurrence_id", ErrInvalidInput)
	}
	if scope == "following" {
		if !rid.After(baseProj.Start) {
			return s.DeleteObject(ctx, userID, obj.CalendarID, obj.ResourceName, "")
		}
		if err := truncateSeriesBefore(master, rid, baseProj.AllDay, loc); err != nil {
			return err
		}
		removeOverridesFrom(parsed, rid, loc)
		data, err := encodeCalendarData(parsed)
		if err != nil {
			return err
		}
		_, _, err = s.PutObject(ctx, userID, cal.ID, obj.ResourceName, data, "", false)
		return err
	}
	if master.Props.Get(ical.PropRecurrenceRule) == nil && master.Props.Get(ical.PropRecurrenceDates) == nil && len(overrides) == 0 {
		return s.DeleteObject(ctx, userID, obj.CalendarID, obj.ResourceName, "")
	}
	if override := findOverride(overrides, rid, loc); override != nil {
		children := parsed.Children[:0]
		for _, child := range parsed.Children {
			if child != override {
				children = append(children, child)
			}
		}
		parsed.Children = children
	}
	addExDate(master, rid, baseProj.AllDay, loc)
	data, err := encodeCalendarData(parsed)
	if err != nil {
		return err
	}
	_, _, err = s.PutObject(ctx, userID, cal.ID, obj.ResourceName, data, "", false)
	return err
}

func addExDate(master *ical.Component, rid time.Time, allDay bool, loc *time.Location) {
	key := recurrenceKey(rid)
	for _, prop := range master.Props.Values(ical.PropExceptionDates) {
		for _, value := range strings.Split(prop.Value, ",") {
			tzid := ""
			if prop.Params != nil {
				tzid = prop.Params.Get(ical.PropTimezoneID)
			}
			if t, _, err := parseRawDateTime(strings.TrimSpace(value), tzid, loc); err == nil && recurrenceKey(t) == key {
				return
			}
		}
	}
	prop := ical.NewProp(ical.PropExceptionDates)
	if allDay {
		prop.SetDate(rid)
	} else if loc == time.UTC {
		prop.SetDateTime(rid.UTC())
	} else {
		prop.SetDateTime(rid.In(loc))
	}
	master.Props.Add(prop)
}

func (s *Service) DuplicateEvent(ctx context.Context, userID, eventID int64) (EventDetail, error) {
	obj, err := s.GetObjectByID(ctx, eventID)
	if err != nil {
		return EventDetail{}, err
	}
	cal, err := s.calendarAccess(ctx, userID, obj.CalendarID)
	if err != nil {
		return EventDetail{}, err
	}
	if !cal.Role.CanWrite() {
		return EventDetail{}, ErrForbidden
	}
	parsed, err := parseCalendarData([]byte(obj.ICal))
	if err != nil {
		return EventDetail{}, err
	}
	events := eventComponents(parsed)
	if len(events) == 0 {
		return EventDetail{}, ErrNotFound
	}
	newUID := uuid.NewString()
	for _, event := range events {
		event.Props.SetText(ical.PropUID, newUID)
		event.Props.SetDateTime(ical.PropCreated, time.Now().UTC())
		event.Props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
		event.Props.SetDateTime(ical.PropLastModified, time.Now().UTC())
	}
	data, err := encodeCalendarData(parsed)
	if err != nil {
		return EventDetail{}, err
	}
	saved, _, err := s.PutObject(ctx, userID, cal.ID, safeResourceName(newUID), data, "", false)
	if err != nil {
		return EventDetail{}, err
	}
	return s.eventDetailFor(ctx, userID, saved.ID)
}
