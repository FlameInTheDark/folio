package calendar

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	dbcalendar "github.com/FlameInTheDark/folio/internal/database/calendar"
	"github.com/emersion/go-ical"
	"github.com/google/uuid"
)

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

func (s *Service) ValidateObjectData(cal Calendar, data []byte) error {
	parsed, err := parseCalendarData(data)
	if err != nil {
		return err
	}
	_, _, err = inspectCalendar(parsed, cal.Timezone, true)
	return err
}
