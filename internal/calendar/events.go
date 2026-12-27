package calendar

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/emersion/go-ical"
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

// DeleteObjectsForTest / cleanup helpers are intentionally omitted.
