package calendar

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	dbcalendar "github.com/FlameInTheDark/folio/internal/database/calendar"
	"github.com/FlameInTheDark/folio/internal/userprefs"
	"github.com/emersion/go-ical"
	"github.com/google/uuid"
)

const maxOccurrencesPerObject = 5000

func cloneProp(p ical.Prop) ical.Prop {
	clone := p
	clone.Params = ical.Params{}
	for k, values := range p.Params {
		clone.Params[k] = append([]string(nil), values...)
	}
	return clone
}

func cloneComponent(c *ical.Component) *ical.Component {
	if c == nil {
		return nil
	}
	clone := &ical.Component{Name: c.Name, Props: ical.Props{}, Children: make([]*ical.Component, 0, len(c.Children))}
	for _, props := range c.Props {
		for _, prop := range props {
			copied := cloneProp(prop)
			clone.Props.Add(&copied)
		}
	}
	for _, child := range c.Children {
		clone.Children = append(clone.Children, cloneComponent(child))
	}
	return clone
}

func eventTimezone(master *ical.Component, calendarTZ string) string {
	prop := master.Props.Get(ical.PropDateTimeStart)
	if prop == nil {
		if calendarTZ == "" {
			return "UTC"
		}
		return calendarTZ
	}
	if hasValueTypeDate(prop) {
		if calendarTZ == "" {
			return "UTC"
		}
		return calendarTZ
	}
	if tzid := prop.Params.Get(ical.PropTimezoneID); tzid != "" {
		if _, err := time.LoadLocation(tzid); err == nil {
			return tzid
		}
	}
	if strings.HasSuffix(prop.Value, "Z") {
		return "UTC"
	}
	if calendarTZ == "" {
		return "UTC"
	}
	return calendarTZ
}

func masterAndOverrides(events []*ical.Component) (*ical.Component, []*ical.Component) {
	var master *ical.Component
	overrides := make([]*ical.Component, 0, len(events))
	for _, event := range events {
		if event.Props.Get(ical.PropRecurrenceID) == nil {
			if master == nil {
				master = event
			}
		} else {
			overrides = append(overrides, event)
		}
	}
	if master == nil && len(events) > 0 {
		master = events[0]
	}
	return master, overrides
}

func recurrenceKey(t time.Time) int64 {
	return t.UTC().Unix()
}

func parseOverrideID(event *ical.Component, loc *time.Location) (time.Time, bool, error) {
	prop := event.Props.Get(ical.PropRecurrenceID)
	if prop == nil {
		return time.Time{}, false, fmt.Errorf("missing RECURRENCE-ID")
	}
	return parsePropDateTime(prop, loc)
}

func occurrenceFromProjection(obj EventObject, cal Calendar, proj EventProjection, start, end time.Time, allDay bool, editable bool, recurrenceID string) Occurrence {
	categories := proj.Categories
	if categories == nil {
		categories = []string{}
	}
	reminders := proj.Reminders
	if reminders == nil {
		reminders = []Reminder{}
	}
	return Occurrence{
		ID:            obj.ID,
		CalendarID:    cal.ID,
		CalendarName:  cal.Name,
		CalendarColor: cal.EffectiveColor,
		Title:         proj.Title,
		Description:   proj.Description,
		Location:      proj.Location,
		URL:           proj.URL,
		Status:        proj.Status,
		Transparency:  proj.Transparency,
		Categories:    categories,
		Reminders:     reminders,
		Start:         formatEventTime(start, allDay),
		End:           formatEventTime(end, allDay),
		AllDay:        allDay,
		Timezone:      proj.Timezone,
		Recurring:     recurrenceID != "",
		RecurrenceID:  recurrenceID,
		Editable:      editable,
	}
}

func expandObject(obj EventObject, cal Calendar, rangeStart, rangeEnd time.Time, editable bool) ([]Occurrence, error) {
	parsed, err := parseCalendarData([]byte(obj.ICal))
	if err != nil {
		return nil, err
	}
	master, overrides := masterAndOverrides(eventComponents(parsed))
	if master == nil {
		return nil, nil
	}
	tz := eventTimezone(master, cal.Timezone)
	loc := locationFor(tz)
	masterProj, err := eventProjection(master, tz)
	if err != nil {
		return nil, err
	}
	masterProj.Recurring = obj.Recurring
	overrideByKey := make(map[int64]*ical.Component, len(overrides))
	overrideTimes := make(map[int64]time.Time, len(overrides))
	for _, override := range overrides {
		rid, allDay, err := parseOverrideID(override, loc)
		if err != nil {
			continue
		}
		key := recurrenceKey(rid)
		overrideByKey[key] = override
		if allDay {
			rid = time.Date(rid.Year(), rid.Month(), rid.Day(), 0, 0, 0, 0, loc)
		}
		overrideTimes[key] = rid
	}
	duration := masterProj.End.Sub(masterProj.Start)
	if masterProj.AllDay {
		days := daysBetween(masterProj.Start, masterProj.End)
		if days > 0 {
			duration = time.Duration(days) * 24 * time.Hour
		}
	}
	set, err := recurrenceSetFor(master, loc, masterProj.Start)
	if err != nil {
		return nil, err
	}
	results := make([]Occurrence, 0, 8)
	usedOverrides := make(map[int64]bool, len(overrides))
	appendOccurrence := func(proj EventProjection, start, end time.Time, allDay bool, recurrenceID string) {
		if end.IsZero() || !end.After(start) {
			end = start.Add(time.Hour)
		}
		if !start.Before(rangeEnd) || !end.After(rangeStart) {
			if !end.Equal(start) || start.Before(rangeStart) || !start.Before(rangeEnd) {
				return
			}
		}
		results = append(results, occurrenceFromProjection(obj, cal, proj, start, end, allDay, editable, recurrenceID))
	}
	if set == nil {
		if master.Props.Get(ical.PropRecurrenceID) == nil && len(overrides) == 0 {
			appendOccurrence(masterProj, masterProj.Start, masterProj.End, masterProj.AllDay, "")
			return results, nil
		}
		// Fall back to the master if the rule could not be parsed.
		appendOccurrence(masterProj, masterProj.Start, masterProj.End, masterProj.AllDay, "")
	} else {
		starts := set.Between(rangeStart.Add(-duration), rangeEnd, true)
		if len(starts) > maxOccurrencesPerObject {
			starts = starts[:maxOccurrencesPerObject]
		}
		for _, start := range starts {
			key := recurrenceKey(start)
			if override, ok := overrideByKey[key]; ok {
				usedOverrides[key] = true
				overrideTZ := eventTimezone(override, tz)
				overrideLoc := locationFor(overrideTZ)
				proj, err := eventProjection(override, overrideTZ)
				if err != nil {
					continue
				}
				proj.Recurring = true
				rid := formatEventTime(overrideTimes[key], masterProj.AllDay)
				_ = overrideLoc
				appendOccurrence(proj, proj.Start, proj.End, proj.AllDay, rid)
				continue
			}
			end := start.Add(duration)
			recurrenceID := formatEventTime(start, masterProj.AllDay)
			appendOccurrence(masterProj, start, end, masterProj.AllDay, recurrenceID)
		}
	}
	for key, override := range overrideByKey {
		if usedOverrides[key] {
			continue
		}
		overrideTZ := eventTimezone(override, tz)
		proj, err := eventProjection(override, overrideTZ)
		if err != nil {
			continue
		}
		proj.Recurring = true
		rid := formatEventTime(overrideTimes[key], masterProj.AllDay)
		appendOccurrence(proj, proj.Start, proj.End, proj.AllDay, rid)
	}
	return results, nil
}

func daysBetween(start, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	days := 0
	cursor := start
	for cursor.AddDate(0, 0, 1).Before(end) {
		cursor = cursor.AddDate(0, 0, 1)
		days++
	}
	if cursor.Before(end) {
		days++
	}
	return days
}

func eventDetailFromObject(obj EventObject, cal Calendar) (EventDetail, error) {
	parsed, err := parseCalendarData([]byte(obj.ICal))
	if err != nil {
		return EventDetail{}, err
	}
	master, _ := masterAndOverrides(eventComponents(parsed))
	if master == nil {
		return EventDetail{}, ErrNotFound
	}
	tz := eventTimezone(master, cal.Timezone)
	proj, err := eventProjection(master, tz)
	if err != nil {
		return EventDetail{}, err
	}
	proj.Recurring = obj.Recurring
	categories := proj.Categories
	if categories == nil {
		categories = []string{}
	}
	reminders := proj.Reminders
	if reminders == nil {
		reminders = []Reminder{}
	}
	return EventDetail{
		ID:           obj.ID,
		CalendarID:   obj.CalendarID,
		ResourceName: obj.ResourceName,
		UID:          obj.UID,
		ETag:         obj.ETag,
		Title:        proj.Title,
		Description:  proj.Description,
		Location:     proj.Location,
		URL:          proj.URL,
		Status:       proj.Status,
		Transparency: proj.Transparency,
		Visibility:   proj.Visibility,
		Categories:   categories,
		Reminders:    reminders,
		Start:        formatEventTime(proj.Start, proj.AllDay),
		End:          formatEventTime(proj.End, proj.AllDay),
		StartLocal:   formatLocalDateTime(proj.Start, proj.AllDay),
		EndLocal:     formatLocalDateTime(proj.End, proj.AllDay),
		Timezone:     tz,
		AllDay:       proj.AllDay,
		Recurring:    proj.Recurring,
		RRule:        proj.RRule,
		UpdatedAt:    obj.UpdatedAt,
	}, nil
}

func (s *Service) ListOccurrences(ctx context.Context, userID int64, calendarIDs []int64, start, end time.Time) ([]Occurrence, error) {
	if s.cache == nil {
		return s.listOccurrences(ctx, userID, calendarIDs, start, end)
	}
	idPart := "all"
	if len(calendarIDs) > 0 {
		ids := append([]int64(nil), calendarIDs...)
		for i := 1; i < len(ids); i++ {
			for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
				ids[j], ids[j-1] = ids[j-1], ids[j]
			}
		}
		idPart = fmt.Sprint(ids)
	}
	key := fmt.Sprintf("calendar:occ:%d:%d:%s:%d:%d", userID, s.userVersion(ctx, userID), idPart, start.UTC().UnixNano(), end.UTC().UnixNano())
	return cache.GetOrLoad(ctx, s.cache, key, calendarOccurrenceTTL, func(ctx context.Context) ([]Occurrence, error) {
		return s.listOccurrences(ctx, userID, calendarIDs, start, end)
	})
}

func (s *Service) listOccurrences(ctx context.Context, userID int64, calendarIDs []int64, start, end time.Time) ([]Occurrence, error) {
	calendars, err := s.ListCalendars(ctx, userID)
	if err != nil {
		return nil, err
	}
	allowed := make(map[int64]Calendar, len(calendars))
	for _, cal := range calendars {
		allowed[cal.ID] = cal
	}
	if len(calendarIDs) == 0 {
		calendarIDs = make([]int64, 0, len(allowed))
		for id := range allowed {
			calendarIDs = append(calendarIDs, id)
		}
	}
	filtered := make([]int64, 0, len(calendarIDs))
	for _, id := range calendarIDs {
		if _, ok := allowed[id]; ok {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) == 0 {
		return []Occurrence{}, nil
	}
	objects, err := s.ListObjectsForRange(ctx, filtered, start, end)
	if err != nil {
		return nil, err
	}
	results := make([]Occurrence, 0, len(objects))
	for _, obj := range objects {
		cal := allowed[obj.CalendarID]
		if cal.Hidden {
			continue
		}
		items, err := expandObject(obj, cal, start, end, cal.Role.CanWrite())
		if err != nil {
			slog.Warn("unable to expand calendar object", slog.Int64("object_id", obj.ID), slog.String("error", err.Error()))
			continue
		}
		results = append(results, items...)
	}
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Start == results[j].Start {
			return results[i].Title < results[j].Title
		}
		return results[i].Start < results[j].Start
	})
	return results, nil
}

func (s *Service) GetEvent(ctx context.Context, userID, eventID int64) (EventDetail, error) {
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

func (s *Service) ImportICS(ctx context.Context, userID, calendarID int64, data []byte) (ImportResult, error) {
	cal, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return ImportResult{}, err
	}
	if !cal.Role.CanWrite() {
		return ImportResult{}, ErrForbidden
	}
	if int64(len(data)) > 20<<20 {
		return ImportResult{}, fmt.Errorf("%w: calendar file is too large", ErrInvalidInput)
	}
	parsed, err := parseCalendarData(data)
	if err != nil {
		return ImportResult{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	stripMethodFromImport(parsed)
	tzComponents := make([]*ical.Component, 0, 2)
	type group struct {
		events []*ical.Component
	}
	groups := make(map[string]*group)
	order := make([]string, 0, 8)
	for _, child := range parsed.Children {
		switch child.Name {
		case ical.CompTimezone:
			tzComponents = append(tzComponents, child)
		case ical.CompEvent:
			uid := strings.TrimSpace(propText(child.Props, ical.PropUID))
			if uid == "" {
				uid = uuid.NewString()
				child.Props.SetText(ical.PropUID, uid)
			}
			if groups[uid] == nil {
				groups[uid] = &group{}
				order = append(order, uid)
			}
			groups[uid].events = append(groups[uid].events, child)
		default:
			return ImportResult{}, fmt.Errorf("%w: unsupported component %s", ErrInvalidInput, child.Name)
		}
	}
	result := ImportResult{Errors: []string{}}
	for _, uid := range order {
		if len(order) > 5000 {
			break
		}
		g := groups[uid]
		doc := ical.NewCalendar()
		doc.Props.SetText(ical.PropProductID, prodID)
		doc.Props.SetText(ical.PropVersion, "2.0")
		doc.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
		doc.Children = append(doc.Children, tzComponents...)
		doc.Children = append(doc.Children, g.events...)
		encoded, err := encodeCalendarData(doc)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", uid, err))
			continue
		}
		if _, existsErr := s.GetObjectByResource(ctx, calendarID, safeResourceName(uid)); existsErr == nil {
			// Check whether the existing object already has this UID.
			if existing, err := s.q.GetCalendarObjectByUID(ctx, dbcalendar.GetCalendarObjectByUIDParams{CalendarID: calendarID, Uid: uid}); err == nil && existing.CalendarID == calendarID {
				result.Skipped++
				continue
			}
		}
		if _, _, err := s.PutObject(ctx, userID, calendarID, safeResourceName(uid), encoded, "", false); err != nil {
			if errors.Is(err, ErrConflict) {
				result.Skipped++
				continue
			}
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", uid, err))
			continue
		}
		result.Imported++
	}
	return result, nil
}

func (s *Service) ExportCalendar(ctx context.Context, userID, calendarID int64) (CalendarExportFile, error) {
	cal, err := s.calendarAccess(ctx, userID, calendarID)
	if err != nil {
		return CalendarExportFile{}, err
	}
	objects, err := s.ListObjects(ctx, calendarID)
	if err != nil {
		return CalendarExportFile{}, err
	}
	out := ical.NewCalendar()
	out.Props.SetText(ical.PropProductID, prodID)
	out.Props.SetText(ical.PropVersion, "2.0")
	out.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
	seenTZ := map[string]bool{}
	for _, obj := range objects {
		parsed, err := parseCalendarData([]byte(obj.ICal))
		if err != nil {
			continue
		}
		for _, child := range parsed.Children {
			if child.Name == ical.CompTimezone {
				tzid := propText(child.Props, ical.PropTimezoneID)
				if tzid != "" && seenTZ[tzid] {
					continue
				}
				seenTZ[tzid] = true
				out.Children = append(out.Children, cloneComponent(child))
			}
		}
		for _, child := range parsed.Children {
			if child.Name == ical.CompEvent {
				out.Children = append(out.Children, cloneComponent(child))
			}
		}
	}
	data, err := encodeCalendarData(out)
	if err != nil {
		return CalendarExportFile{}, err
	}
	return CalendarExportFile{Name: cal.URIName + ".ics", Data: data}, nil
}

func (s *Service) ExportEvent(ctx context.Context, userID, eventID int64) (CalendarExportFile, error) {
	obj, err := s.GetObjectByID(ctx, eventID)
	if err != nil {
		return CalendarExportFile{}, err
	}
	if _, err := s.calendarAccess(ctx, userID, obj.CalendarID); err != nil {
		return CalendarExportFile{}, err
	}
	return CalendarExportFile{Name: safeResourceName(obj.UID), Data: []byte(obj.ICal)}, nil
}

// FilterObjectsByRange is used by CalDAV calendar-query REPORT responses.
func (s *Service) FilterObjectsByRange(cal Calendar, objects []EventObject, start, end time.Time) []EventObject {
	if start.IsZero() && end.IsZero() {
		return objects
	}
	if end.IsZero() {
		end = start.AddDate(1, 0, 0)
	}
	if start.IsZero() {
		start = end.AddDate(-1, 0, 0)
	}
	out := make([]EventObject, 0, len(objects))
	for _, obj := range objects {
		occurrences, err := expandObject(obj, cal, start, end, true)
		if err != nil {
			continue
		}
		if len(occurrences) > 0 {
			out = append(out, obj)
		}
	}
	return out
}

// DeleteObjectsForTest / cleanup helpers are intentionally omitted.

func (s *Service) ValidateObjectData(cal Calendar, data []byte) error {
	parsed, err := parseCalendarData(data)
	if err != nil {
		return err
	}
	_, _, err = inspectCalendar(parsed, cal.Timezone, true)
	return err
}
