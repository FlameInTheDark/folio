package calendar

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
	"github.com/teambition/rrule-go"
)

const prodID = "-//Folio//Calendar//EN"

type objectMeta struct {
	UID        string
	Summary    string
	DTStartUTC *time.Time
	DTEndUTC   *time.Time
	AllDay     bool
	Recurring  bool
}

func parseCalendarData(data []byte) (*ical.Calendar, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("calendar data is empty")
	}
	dec := ical.NewDecoder(bytes.NewReader(data))
	cal, err := dec.Decode()
	if err != nil {
		return nil, fmt.Errorf("invalid iCalendar data: %w", err)
	}
	if cal == nil || cal.Component == nil || cal.Name != ical.CompCalendar {
		return nil, fmt.Errorf("expected VCALENDAR")
	}
	return cal, nil
}

func encodeCalendarData(cal *ical.Calendar) ([]byte, error) {
	var buf bytes.Buffer
	if err := ical.NewEncoder(&buf).Encode(cal); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func eventComponents(cal *ical.Calendar) []*ical.Component {
	out := make([]*ical.Component, 0, len(cal.Children))
	for _, child := range cal.Children {
		if child.Name == ical.CompEvent {
			out = append(out, child)
		}
	}
	return out
}

func locationFor(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.UTC
}

func validateTimezone(tz string) (string, *time.Location, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return "", nil, fmt.Errorf("invalid timezone %q", tz)
	}
	return tz, loc, nil
}

func hasValueTypeDate(prop *ical.Prop) bool {
	if prop == nil {
		return false
	}
	if strings.EqualFold(string(prop.ValueType()), string(ical.ValueDate)) {
		return true
	}
	return len(prop.Value) == 8 && !strings.Contains(prop.Value, "T")
}

func parseRawDateTime(value, tzid string, defaultLoc *time.Location) (time.Time, bool, error) {
	value = strings.TrimSpace(value)
	if defaultLoc == nil {
		defaultLoc = time.UTC
	}
	loc := defaultLoc
	if tzid != "" {
		if loaded, err := time.LoadLocation(tzid); err == nil {
			loc = loaded
		}
	}
	if len(value) == 8 && !strings.Contains(value, "T") {
		t, err := time.ParseInLocation("20060102", value, loc)
		return t, true, err
	}
	if strings.HasSuffix(value, "Z") {
		t, err := time.ParseInLocation("20060102T150405Z", value, time.UTC)
		return t, false, err
	}
	if len(value) >= 15 {
		t, err := time.ParseInLocation("20060102T150405", value, loc)
		return t, false, err
	}
	return time.Time{}, false, fmt.Errorf("invalid iCalendar date-time %q", value)
}

func parsePropDateTime(prop *ical.Prop, defaultLoc *time.Location) (time.Time, bool, error) {
	if prop == nil {
		return time.Time{}, false, fmt.Errorf("missing date-time property")
	}
	tzid := ""
	if prop.Params != nil {
		tzid = prop.Params.Get(ical.PropTimezoneID)
	}
	if t, allDay, err := parseRawDateTime(prop.Value, tzid, defaultLoc); err == nil {
		return t, allDay, nil
	}
	if t, err := prop.DateTime(defaultLoc); err == nil {
		return t, hasValueTypeDate(prop), nil
	}
	return time.Time{}, false, fmt.Errorf("invalid date-time value %q", prop.Value)
}

func eventStart(event *ical.Component, loc *time.Location) (time.Time, bool, error) {
	return parsePropDateTime(event.Props.Get(ical.PropDateTimeStart), loc)
}

func eventEnd(event *ical.Component, start time.Time, allDay bool, loc *time.Location) (time.Time, error) {
	if prop := event.Props.Get(ical.PropDateTimeEnd); prop != nil {
		end, _, err := parsePropDateTime(prop, loc)
		return end, err
	}
	if prop := event.Props.Get("DURATION"); prop != nil {
		dur, err := parseICalDuration(prop.Value)
		if err != nil {
			return time.Time{}, err
		}
		return start.Add(dur), nil
	}
	if allDay {
		return start.AddDate(0, 0, 1), nil
	}
	return start, nil
}

// propText returns the text of a property. Properties of another type, such as
// URL and RRULE, cannot be decoded as text and are returned as written.
func propText(props ical.Props, name string) string {
	prop := props.Get(name)
	if prop == nil {
		return ""
	}
	value, err := prop.Text()
	if err != nil {
		return prop.Value
	}
	return value
}

func eventProjection(event *ical.Component, calendarTZ string) (EventProjection, error) {
	tz := calendarTZ
	if tz == "" {
		tz = "UTC"
	}
	loc := locationFor(tz)
	start, allDay, err := eventStart(event, loc)
	if err != nil {
		return EventProjection{}, err
	}
	end, err := eventEnd(event, start, allDay, loc)
	if err != nil {
		return EventProjection{}, err
	}
	status := strings.ToUpper(strings.TrimSpace(propText(event.Props, ical.PropStatus)))
	if status == "" {
		status = string(ical.EventConfirmed)
	}
	transparency := strings.ToUpper(strings.TrimSpace(propText(event.Props, ical.PropTransparency)))
	if transparency == "" {
		transparency = "OPAQUE"
	}
	visibility := strings.ToUpper(strings.TrimSpace(propText(event.Props, ical.PropClass)))
	if visibility == "" {
		visibility = "PUBLIC"
	}
	categories := make([]string, 0, 2)
	for _, prop := range event.Props.Values(ical.PropCategories) {
		if values, err := prop.TextList(); err == nil {
			categories = append(categories, values...)
		}
	}
	reminders := make([]Reminder, 0, 2)
	for _, child := range event.Children {
		if child.Name != "VALARM" {
			continue
		}
		trigger := child.Props.Get("TRIGGER")
		if trigger == nil {
			continue
		}
		if minutes, ok := parseReminderTrigger(trigger.Value); ok {
			if strings.EqualFold(strings.TrimSpace(trigger.Params.Get("RELATED")), "END") && !end.IsZero() {
				span := int(end.Sub(start) / time.Minute)
				minutes = span - minutes
				if minutes < 0 {
					minutes = 0
				}
			}
			reminders = append(reminders, Reminder{MinutesBefore: minutes})
		}
	}
	rruleValue := ""
	if prop := event.Props.Get(ical.PropRecurrenceRule); prop != nil {
		rruleValue = strings.TrimSpace(strings.TrimPrefix(prop.Value, "RRULE:"))
	}
	recurring := rruleValue != "" || event.Props.Get(ical.PropRecurrenceDates) != nil
	if visibility == "PRIVATE" || visibility == "CONFIDENTIAL" {
		visibility = "PRIVATE"
	} else {
		visibility = "PUBLIC"
	}
	if status != string(ical.EventTentative) && status != string(ical.EventCancelled) {
		status = string(ical.EventConfirmed)
	}
	if transparency != "TRANSPARENT" {
		transparency = "OPAQUE"
	}
	return EventProjection{
		Title:        propText(event.Props, ical.PropSummary),
		Description:  propText(event.Props, ical.PropDescription),
		Location:     propText(event.Props, ical.PropLocation),
		URL:          propText(event.Props, ical.PropURL),
		Status:       status,
		Transparency: transparency,
		Visibility:   visibility,
		Categories:   categories,
		Reminders:    reminders,
		RRule:        rruleValue,
		Start:        start,
		End:          end,
		AllDay:       allDay,
		Timezone:     tz,
		Recurring:    recurring,
	}, nil
}

func inspectCalendar(cal *ical.Calendar, defaultTZ string, rejectMethod bool) (objectMeta, *ical.Component, error) {
	if rejectMethod && cal.Props.Get(ical.PropMethod) != nil {
		return objectMeta{}, nil, fmt.Errorf("calendar object resources must not contain METHOD")
	}
	events := make([]*ical.Component, 0, 2)
	for _, child := range cal.Children {
		switch child.Name {
		case ical.CompEvent:
			events = append(events, child)
		case ical.CompTimezone:
			// Valid timezone definitions are preserved as part of the object.
		default:
			return objectMeta{}, nil, fmt.Errorf("unsupported calendar component %s", child.Name)
		}
	}
	if len(events) == 0 {
		return objectMeta{}, nil, fmt.Errorf("calendar has no VEVENT component")
	}
	uid := ""
	var master *ical.Component
	for _, event := range events {
		eventUID := strings.TrimSpace(propText(event.Props, ical.PropUID))
		if eventUID == "" {
			return objectMeta{}, nil, fmt.Errorf("event is missing UID")
		}
		if uid == "" {
			uid = eventUID
		} else if uid != eventUID {
			return objectMeta{}, nil, fmt.Errorf("calendar object contains multiple UIDs")
		}
		if event.Props.Get(ical.PropRecurrenceID) == nil {
			if master != nil {
				return objectMeta{}, nil, fmt.Errorf("calendar object contains multiple master events")
			}
			master = event
		}
	}
	if master == nil {
		master = events[0]
	}
	loc := locationFor(defaultTZ)
	start, allDay, err := eventStart(master, loc)
	if err != nil {
		return objectMeta{}, nil, err
	}
	end, err := eventEnd(master, start, allDay, loc)
	if err != nil {
		return objectMeta{}, nil, err
	}
	startUTC := start.UTC()
	endUTC := end.UTC()
	recurring := master.Props.Get(ical.PropRecurrenceRule) != nil ||
		master.Props.Get(ical.PropRecurrenceDates) != nil ||
		len(events) > 1
	return objectMeta{
		UID:        uid,
		Summary:    propText(master.Props, ical.PropSummary),
		DTStartUTC: &startUTC,
		DTEndUTC:   &endUTC,
		AllDay:     allDay,
		Recurring:  recurring,
	}, master, nil
}

func etagForData(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func normalizeETag(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "*" {
		return value
	}
	if strings.HasPrefix(value, "W/") || strings.HasPrefix(value, "w/") {
		value = value[2:]
	}
	return strings.Trim(value, `"`)
}

func etagMatches(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" || header == "*" {
		return true
	}
	want := normalizeETag(etag)
	for _, part := range strings.Split(header, ",") {
		if normalizeETag(part) == want {
			return true
		}
	}
	return false
}

func parseICalDuration(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("empty duration")
	}
	sign := time.Duration(1)
	if value[0] == '+' {
		value = value[1:]
	} else if value[0] == '-' {
		sign = -1
		value = value[1:]
	}
	if !strings.HasPrefix(value, "P") {
		return 0, fmt.Errorf("invalid duration %q", value)
	}
	value = value[1:]
	datePart := value
	timePart := ""
	if idx := strings.IndexByte(value, 'T'); idx >= 0 {
		datePart = value[:idx]
		timePart = value[idx+1:]
	}
	var total time.Duration
	parse := func(part string, units map[byte]time.Duration) error {
		for i := 0; i < len(part); {
			j := i
			for j < len(part) && part[j] >= '0' && part[j] <= '9' {
				j++
			}
			if j == i || j >= len(part) {
				return fmt.Errorf("invalid duration %q", value)
			}
			n, err := strconv.Atoi(part[i:j])
			if err != nil {
				return err
			}
			unit, ok := units[part[j]]
			if !ok {
				return fmt.Errorf("invalid duration unit %q", string(part[j]))
			}
			total += time.Duration(n) * unit
			i = j + 1
		}
		return nil
	}
	if err := parse(datePart, map[byte]time.Duration{'W': 7 * 24 * time.Hour, 'D': 24 * time.Hour}); err != nil {
		return 0, err
	}
	if err := parse(timePart, map[byte]time.Duration{'H': time.Hour, 'M': time.Minute, 'S': time.Second}); err != nil {
		return 0, err
	}
	return sign * total, nil
}

func parseReminderTrigger(value string) (int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	dur, err := parseICalDuration(value)
	if err != nil {
		return 0, false
	}
	if dur > 0 {
		dur = -dur
	}
	minutes := int((-dur) / time.Minute)
	if minutes < 0 {
		minutes = 0
	}
	return minutes, true
}

func formatReminderTrigger(minutes int) string {
	if minutes < 0 {
		minutes = 0
	}
	if minutes == 0 {
		return "PT0S"
	}
	if minutes%1440 == 0 {
		return fmt.Sprintf("-P%dD", minutes/1440)
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("-PT%dH", minutes/60)
	}
	return fmt.Sprintf("-PT%dM", minutes)
}

func parseDateList(props []ical.Prop, loc *time.Location) []time.Time {
	out := make([]time.Time, 0, len(props))
	for _, prop := range props {
		tzid := ""
		if prop.Params != nil {
			tzid = prop.Params.Get(ical.PropTimezoneID)
		}
		for _, value := range strings.Split(prop.Value, ",") {
			if t, _, err := parseRawDateTime(strings.TrimSpace(value), tzid, loc); err == nil {
				out = append(out, t)
			}
		}
	}
	return out
}

func recurrenceSetFor(comp *ical.Component, loc *time.Location, start time.Time) (*rrule.Set, error) {
	hasRule := comp.Props.Get(ical.PropRecurrenceRule) != nil
	rdates := parseDateList(comp.Props.Values(ical.PropRecurrenceDates), loc)
	exdates := parseDateList(comp.Props.Values(ical.PropExceptionDates), loc)
	if !hasRule && len(rdates) == 0 {
		return nil, nil
	}
	set := &rrule.Set{}
	if hasRule {
		opt, err := comp.Props.RecurrenceRule()
		if err != nil {
			return nil, err
		}
		// A date-only UNTIL includes that whole day, wherever the event takes place.
		if untilIsDate(propText(comp.Props, ical.PropRecurrenceRule)) {
			y, m, d := opt.Until.Date()
			opt.Until = time.Date(y, m, d, 23, 59, 59, 0, loc)
		}
		rule, err := rrule.NewRRule(*opt)
		if err != nil {
			return nil, err
		}
		set.RRule(rule)
	}
	set.DTStart(start)
	for _, d := range rdates {
		set.RDate(d)
	}
	for _, d := range exdates {
		set.ExDate(d)
	}
	return set, nil
}

func untilIsDate(rule string) bool {
	for _, part := range strings.Split(strings.ToUpper(rule), ";") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(part), "UNTIL="); ok {
			return len(value) == 8
		}
	}
	return false
}

// remainingRule returns the rule for the part of a series that starts at rid.
// A COUNT covers the whole series, so occurrences before rid are taken off it.
func remainingRule(master *ical.Component, rid time.Time, loc *time.Location, start time.Time) (string, error) {
	rule := propText(master.Props, ical.PropRecurrenceRule)
	opt, err := master.Props.RecurrenceRule()
	if err != nil || opt == nil || opt.Count == 0 {
		return rule, err
	}
	opt.Dtstart = start.In(loc)
	parsed, err := rrule.NewRRule(*opt)
	if err != nil {
		return "", err
	}
	left := opt.Count - len(parsed.Between(start, rid.Add(-time.Second), true))
	parts := strings.Split(rule, ";")
	for i, part := range parts {
		if strings.HasPrefix(strings.ToUpper(part), "COUNT=") {
			parts[i] = "COUNT=" + strconv.Itoa(max(left, 1))
		}
	}
	return strings.Join(parts, ";"), nil
}

func validateRRuleValue(value string) error {
	value = strings.TrimSpace(strings.TrimPrefix(value, "RRULE:"))
	if value == "" {
		return nil
	}
	prop := ical.NewProp(ical.PropRecurrenceRule)
	prop.Value = value
	prop.SetValueType(ical.ValueRecurrence)
	props := ical.Props{}
	props.Set(prop)
	if _, err := props.RecurrenceRule(); err != nil {
		return fmt.Errorf("invalid recurrence rule: %w", err)
	}
	return nil
}

func formatLocalDateTime(t time.Time, allDay bool) string {
	if allDay {
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02T15:04")
}

func formatEventTime(t time.Time, allDay bool) string {
	if allDay {
		return t.Format("2006-01-02")
	}
	return t.Format(time.RFC3339)
}

func parseLocalDateTime(value string, allDay bool, loc *time.Location) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, fmt.Errorf("date/time is required")
	}
	if allDay {
		if len(value) >= 10 {
			t, err := time.ParseInLocation("2006-01-02", value[:10], loc)
			if err == nil {
				return t, nil
			}
		}
		return time.Time{}, fmt.Errorf("invalid date %q", value)
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, value, loc); err == nil {
			return t.In(loc), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date/time %q", value)
}

func stripMethodFromImport(cal *ical.Calendar) {
	cal.Props.Del(ical.PropMethod)
}
