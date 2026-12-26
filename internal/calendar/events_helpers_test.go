package calendar

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func strPtr(value string) *string { return &value }

func TestApplyEventFieldsAndValidation(t *testing.T) {
	loc := locationFor("Europe/Berlin")
	start := time.Date(2026, 1, 2, 9, 0, 0, 0, loc)
	end := time.Date(2026, 1, 2, 10, 0, 0, 0, loc)
	reminders := []Reminder{{MinutesBefore: 10}, {MinutesBefore: -5}}
	categories := []string{" work ", "", "important"}
	event := ical.NewComponent(ical.CompEvent)
	patch := EventPatch{
		Title:        strPtr("  Meeting  "),
		Description:  strPtr("  details  "),
		Location:     strPtr(" Room 1 "),
		URL:          strPtr(" https://example.test/meet "),
		Status:       strPtr(" tentative "),
		Transparency: strPtr("transparent"),
		Visibility:   strPtr("confidential"),
		Categories:   &categories,
		Reminders:    &reminders,
		RRule:        strPtr("RRULE:FREQ=DAILY;COUNT=2"),
	}
	if err := applyEventFields(event, patch, loc, start, end, false, "Fallback"); err != nil {
		t.Fatalf("applyEventFields() error = %v", err)
	}
	if got := propText(event.Props, ical.PropSummary); got != "Meeting" {
		t.Fatalf("summary = %q", got)
	}
	if got := propText(event.Props, ical.PropDescription); got != "details" {
		t.Fatalf("description = %q", got)
	}
	if got := propText(event.Props, ical.PropLocation); got != "Room 1" {
		t.Fatalf("location = %q", got)
	}
	if got := propText(event.Props, ical.PropURL); got != "https://example.test/meet" {
		t.Fatalf("url = %q", got)
	}
	if got := propText(event.Props, ical.PropStatus); got != "TENTATIVE" {
		t.Fatalf("status = %q", got)
	}
	if got := propText(event.Props, ical.PropTransparency); got != "TRANSPARENT" {
		t.Fatalf("transparency = %q", got)
	}
	if got := propText(event.Props, ical.PropClass); got != "PRIVATE" {
		t.Fatalf("visibility = %q", got)
	}
	catProp := event.Props.Get(ical.PropCategories)
	if catProp == nil {
		t.Fatal("categories were not set")
	}
	gotCategories, err := catProp.TextList()
	if err != nil || len(gotCategories) != 2 || gotCategories[0] != "work" || gotCategories[1] != "important" {
		t.Fatalf("categories = %v, %v", gotCategories, err)
	}
	if len(event.Children) != 2 {
		t.Fatalf("reminders = %d, want 2", len(event.Children))
	}
	for i, wantTrigger := range []string{"-PT10M", "PT0S"} {
		alarm := event.Children[i]
		if alarm.Name != ical.CompAlarm {
			t.Fatalf("child %d name = %q", i, alarm.Name)
		}
		trigger := alarm.Props.Get(ical.PropTrigger)
		if trigger == nil || trigger.Value != wantTrigger {
			t.Fatalf("child %d trigger = %+v, want %q", i, trigger, wantTrigger)
		}
	}
	rrule := event.Props.Get(ical.PropRecurrenceRule)
	if rrule == nil || rrule.Value != "FREQ=DAILY;COUNT=2" {
		t.Fatalf("rrule = %+v", rrule)
	}
	propStart, allDay, err := eventStart(event, loc)
	if err != nil || allDay || !propStart.Equal(start) {
		t.Fatalf("start = %v, %v, %v; want %v", propStart, allDay, err, start)
	}
	propEnd, err := eventEnd(event, propStart, allDay, loc)
	if err != nil || !propEnd.Equal(end) {
		t.Fatalf("end = %v, %v; want %v", propEnd, err, end)
	}

	// Empty optional values clear existing properties.
	empty := ""
	if err := applyEventFields(event, EventPatch{
		Description: strPtr(empty),
		Location:    strPtr(empty),
		URL:         strPtr(empty),
		Categories:  &[]string{"  "},
		RRule:       strPtr(empty),
		Reminders:   &[]Reminder{},
	}, loc, start, end, false, ""); err != nil {
		t.Fatalf("clearing applyEventFields() error = %v", err)
	}
	for _, propName := range []string{ical.PropDescription, ical.PropLocation, ical.PropURL, ical.PropCategories, ical.PropRecurrenceRule} {
		if event.Props.Get(propName) != nil {
			t.Errorf("%s should have been removed", propName)
		}
	}
	if len(event.Children) != 0 {
		t.Fatalf("alarms should have been removed: %+v", event.Children)
	}

	blankEvent := ical.NewComponent(ical.CompEvent)
	if err := applyEventFields(blankEvent, EventPatch{Title: strPtr("  ")}, loc, start, end, false, "Fallback"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty title error = %v, want ErrInvalidInput", err)
	}
	if err := applyEventFields(blankEvent, EventPatch{}, loc, start, end, false, "Fallback"); err != nil {
		t.Fatalf("fallback title error = %v", err)
	}
	if got := propText(blankEvent.Props, ical.PropSummary); got != "Fallback" {
		t.Fatalf("fallback title = %q", got)
	}
	if err := applyEventFields(ical.NewComponent(ical.CompEvent), EventPatch{}, loc, start, end, false, ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing title error = %v, want ErrInvalidInput", err)
	}

	invalidPatches := []EventPatch{
		{Status: strPtr("bad")},
		{Transparency: strPtr("bad")},
		{Visibility: strPtr("bad")},
		{RRule: strPtr("FREQ=NOPE")},
	}
	for i, patch := range invalidPatches {
		if err := applyEventFields(ical.NewComponent(ical.CompEvent), patch, loc, start, end, false, "Fallback"); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("invalid patch %d error = %v, want ErrInvalidInput", i, err)
		}
	}

	allDayEvent := ical.NewComponent(ical.CompEvent)
	if err := applyEventFields(allDayEvent, EventPatch{Title: strPtr("Holiday")}, loc, start, end, true, ""); err != nil {
		t.Fatalf("all-day applyEventFields() error = %v", err)
	}
	startProp := allDayEvent.Props.Get(ical.PropDateTimeStart)
	if startProp == nil || startProp.Value != "20260102" || !hasValueTypeDate(startProp) {
		t.Fatalf("all-day DTSTART = %+v", startProp)
	}
	if err := applyEventFields(ical.NewComponent(ical.CompEvent), EventPatch{Title: strPtr("X")}, nil, time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC), time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), false, ""); err != nil {
		t.Fatalf("nil location applyEventFields() error = %v", err)
	}
}

func TestResolveEventTimes(t *testing.T) {
	var service *Service
	loc := locationFor("Europe/Berlin")
	baseStart := time.Date(2026, 1, 2, 9, 0, 0, 0, loc)
	baseEnd := time.Date(2026, 1, 2, 10, 30, 0, 0, loc)

	start, end, err := service.resolveEventTimes(EventPatch{StartLocal: strPtr("2026-02-03T10:00")}, time.Time{}, time.Time{}, false, loc, loc, false, true)
	if err != nil {
		t.Fatalf("create resolveEventTimes() error = %v", err)
	}
	if start.Hour() != 10 || end.Sub(start) != time.Hour {
		t.Fatalf("create timed times = %v - %v", start, end)
	}
	start, end, err = service.resolveEventTimes(EventPatch{StartLocal: strPtr("2026-02-03")}, time.Time{}, time.Time{}, false, loc, loc, true, true)
	if err != nil || end.Sub(start) != 24*time.Hour {
		t.Fatalf("create all-day times = %v - %v, %v", start, end, err)
	}
	if _, _, err := service.resolveEventTimes(EventPatch{}, time.Time{}, time.Time{}, false, loc, loc, false, true); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing create start error = %v, want ErrInvalidInput", err)
	}
	if _, _, err := service.resolveEventTimes(EventPatch{StartLocal: strPtr("bad")}, time.Time{}, time.Time{}, false, loc, loc, false, true); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid start error = %v, want ErrInvalidInput", err)
	}
	if _, _, err := service.resolveEventTimes(EventPatch{StartLocal: strPtr("2026-02-03T10:00"), EndLocal: strPtr("2026-02-03T09:00")}, time.Time{}, time.Time{}, false, loc, loc, false, true); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("end before start error = %v, want ErrInvalidInput", err)
	}

	start, end, err = service.resolveEventTimes(EventPatch{StartLocal: strPtr("2026-02-03T12:00")}, baseStart, baseEnd, false, loc, loc, false, false)
	if err != nil || start.Hour() != 12 || end.Sub(start) != 90*time.Minute {
		t.Fatalf("update preserves duration = %v - %v, %v", start, end, err)
	}
	allDayStart := time.Date(2026, 1, 2, 0, 0, 0, 0, loc)
	allDayEnd := time.Date(2026, 1, 4, 0, 0, 0, 0, loc)
	start, end, err = service.resolveEventTimes(EventPatch{}, allDayStart, allDayEnd, true, loc, loc, true, false)
	if err != nil || end.Sub(start) != 48*time.Hour {
		t.Fatalf("update preserves all-day span = %v - %v, %v", start, end, err)
	}
	start, end, err = service.resolveEventTimes(EventPatch{}, baseStart, baseEnd, false, loc, loc, true, false)
	if err != nil || end.Sub(start) != 24*time.Hour {
		t.Fatalf("timed to all-day = %v - %v, %v", start, end, err)
	}
	start, end, err = service.resolveEventTimes(EventPatch{}, baseStart, baseEnd, true, loc, loc, false, false)
	if err != nil || end.Sub(start) != time.Hour {
		t.Fatalf("all-day to timed = %v - %v, %v", start, end, err)
	}
	if _, _, err := service.resolveEventTimes(EventPatch{StartLocal: strPtr("2026-02-03T12:00")}, time.Time{}, time.Time{}, false, loc, loc, false, false); err != nil {
		t.Fatalf("update with zero base duration error = %v", err)
	}

	start, end, err = service.resolveEventTimes(EventPatch{Start: strPtr("2026-02-03T10:00:00Z")}, time.Time{}, time.Time{}, false, loc, loc, false, true)
	if err != nil || start.UTC().Hour() != 10 || end.Sub(start) != time.Hour {
		t.Fatalf("create with Start/RFC3339 = %v - %v, %v", start, end, err)
	}
}

func TestSafeResourceNameAndSequence(t *testing.T) {
	cases := map[string]string{
		"abc-123_foo.ics": "abc-123_foo.ics",
		"abc-123_foo.ICS": "abc-123_foo.ICS",
		"hello world/ü":   "helloworld.ics",
		"UID:1":           "UID1.ics",
	}
	for input, want := range cases {
		if got := safeResourceName(input); got != want {
			t.Errorf("safeResourceName(%q) = %q, want %q", input, got, want)
		}
	}
	empty := safeResourceName("")
	if !strings.HasSuffix(empty, ".ics") || len(empty) <= len(".ics") {
		t.Fatalf("safeResourceName(empty) = %q", empty)
	}
	if empty == safeResourceName("") {
		t.Fatal("empty UID should produce unique resource names")
	}

	sequences := map[string]string{
		"":      "1",
		"0":     "1",
		"5":     "6",
		" 3 ":   "4",
		"-2":    "1",
		"bogus": "1",
	}
	for input, want := range sequences {
		if got := nextSequence(input); got != want {
			t.Errorf("nextSequence(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestParseRecurrenceID(t *testing.T) {
	loc := locationFor("Europe/Berlin")
	if _, err := parseRecurrenceID("", false, loc); err == nil {
		t.Fatal("empty recurrence id should fail")
	}
	if _, err := parseRecurrenceID("not-a-date", false, loc); err == nil {
		t.Fatal("invalid recurrence id should fail")
	}
	allDay, err := parseRecurrenceID("2026-01-02T15:04:05Z", true, loc)
	if err != nil || allDay.Hour() != 0 || allDay.Format("2006-01-02") != "2026-01-02" {
		t.Fatalf("parseRecurrenceID(all-day) = %v, %v", allDay, err)
	}
	timed, err := parseRecurrenceID("2026-01-02T15:04", false, loc)
	if err != nil || timed.Hour() != 15 || timed.Minute() != 4 || timed.Location() != loc {
		t.Fatalf("parseRecurrenceID(timed) = %v, %v", timed, err)
	}
	offset, err := parseRecurrenceID("2026-01-02T15:04:05+01:00", false, loc)
	if err != nil || offset.Hour() != 15 || offset.Location() != loc {
		t.Fatalf("parseRecurrenceID(offset) = %v, %v", offset, err)
	}
}

func TestRecurrenceManipulationHelpers(t *testing.T) {
	loc := locationFor("Europe/Berlin")
	rid := time.Date(2026, 1, 2, 9, 0, 0, 0, loc)

	obj, _ := seriesObject(t, "UTC", "DTSTART;TZID=Europe/Berlin:20260101T090000", "RRULE:FREQ=DAILY;COUNT=5")
	parsed, err := parseCalendarData([]byte(obj.ICal))
	if err != nil {
		t.Fatalf("parseCalendarData() error = %v", err)
	}
	master := eventComponents(parsed)[0]
	if err := truncateSeriesBefore(master, rid, false, loc); err != nil {
		t.Fatalf("truncateSeriesBefore() error = %v", err)
	}
	rule := propText(master.Props, ical.PropRecurrenceRule)
	if rule != "FREQ=DAILY;UNTIL=20260102T075959Z" {
		t.Fatalf("truncated timed rule = %q", rule)
	}
	allDayMaster := eventComponents(parsed)[0]
	prop := ical.NewProp(ical.PropRecurrenceRule)
	prop.Value = "FREQ=DAILY;COUNT=5;INTERVAL=2"
	allDayMaster.Props.Set(prop)
	if err := truncateSeriesBefore(allDayMaster, rid, true, loc); err != nil {
		t.Fatalf("truncateSeriesBefore(all-day) error = %v", err)
	}
	if got := propText(allDayMaster.Props, ical.PropRecurrenceRule); got != "FREQ=DAILY;INTERVAL=2;UNTIL=20260101" {
		t.Fatalf("truncated all-day rule = %q", got)
	}
	noRule := ical.NewComponent(ical.CompEvent)
	if err := truncateSeriesBefore(noRule, rid, false, loc); err != nil {
		t.Fatalf("truncateSeriesBefore(no rule) error = %v", err)
	}
	emptyRule := ical.NewComponent(ical.CompEvent)
	emptyProp := ical.NewProp(ical.PropRecurrenceRule)
	emptyProp.Value = "RRULE:"
	emptyRule.Props.Set(emptyProp)
	if err := truncateSeriesBefore(emptyRule, rid, false, loc); err != nil {
		t.Fatalf("truncateSeriesBefore(empty rule) error = %v", err)
	}

	before := ical.NewComponent(ical.CompEvent)
	setRecurrenceIDProp(before, rid.Add(-24*time.Hour), false, loc)
	target := ical.NewComponent(ical.CompEvent)
	setRecurrenceIDProp(target, rid, false, loc)
	after := ical.NewComponent(ical.CompEvent)
	setRecurrenceIDProp(after, rid.Add(24*time.Hour), false, loc)
	invalid := ical.NewComponent(ical.CompEvent)
	badProp := ical.NewProp(ical.PropRecurrenceID)
	badProp.Value = "not-a-date"
	invalid.Props.Set(badProp)

	cal := &ical.Calendar{Component: ical.NewComponent(ical.CompCalendar)}
	cal.Children = []*ical.Component{master, before, target, after, invalid}
	if found := findOverride([]*ical.Component{invalid, before, target, after}, rid, loc); found != target {
		t.Fatalf("findOverride() = %p, want target %p", found, target)
	}
	if found := findOverride([]*ical.Component{invalid, before}, rid, loc); found != nil {
		t.Fatalf("findOverride() = %p, want nil", found)
	}
	removeOverridesFrom(cal, rid, loc)
	if len(cal.Children) != 3 {
		t.Fatalf("children after removeOverridesFrom = %d, want 3", len(cal.Children))
	}
	if cal.Children[0] != master || cal.Children[1] != before || cal.Children[2] != invalid {
		t.Fatalf("unexpected remaining children: %p %p %p", cal.Children[0], cal.Children[1], cal.Children[2])
	}
}

func TestFilterObjectsByRangeAndValidateObjectData(t *testing.T) {
	cal := Calendar{ID: 2, Name: "Work", Timezone: "UTC", Role: RoleViewer}
	recurring, _ := seriesObject(t, "UTC", "DTSTART:20260101T090000Z", "DTEND:20260101T100000Z", "RRULE:FREQ=DAILY;COUNT=3")
	single, _ := seriesObject(t, "UTC", "DTSTART:20260105T090000Z", "DTEND:20260105T100000Z")
	single.UID = "single"
	single.ICal = strings.Replace(single.ICal, "UID:series", "UID:single", 1)
	invalid, _ := seriesObject(t, "UTC", "DTSTART:nope")
	objects := []EventObject{recurring, single, invalid}

	var service *Service
	all := service.FilterObjectsByRange(cal, objects, time.Time{}, time.Time{})
	if len(all) != len(objects) {
		t.Fatalf("FilterObjectsByRange(zero) = %d, want %d", len(all), len(objects))
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	filtered := service.FilterObjectsByRange(cal, objects, start, end)
	if len(filtered) != 1 || filtered[0].UID != "series" {
		t.Fatalf("FilterObjectsByRange(first day) = %+v", filtered)
	}
	start = time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	end = time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)
	filtered = service.FilterObjectsByRange(cal, objects, start, end)
	if len(filtered) != 1 || filtered[0].UID != "single" {
		t.Fatalf("FilterObjectsByRange(single) = %+v", filtered)
	}
	filtered = service.FilterObjectsByRange(cal, objects, start, time.Time{})
	if len(filtered) != 1 || filtered[0].UID != "single" {
		t.Fatalf("FilterObjectsByRange(open end) = %+v", filtered)
	}

	validCal := Calendar{Timezone: "Europe/Berlin"}
	validData := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:ok\r\nDTSTART;TZID=Europe/Berlin:20260101T090000\r\nDTEND;TZID=Europe/Berlin:20260101T100000\r\nSUMMARY:Ok\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	if err := service.ValidateObjectData(validCal, validData); err != nil {
		t.Fatalf("ValidateObjectData(valid) error = %v", err)
	}
	if err := service.ValidateObjectData(validCal, []byte("not-calendar")); err == nil {
		t.Fatal("invalid calendar data should fail validation")
	}
	methodData := []byte(strings.Replace(string(validData), "VERSION:2.0\r\n", "VERSION:2.0\r\nMETHOD:REQUEST\r\n", 1))
	if err := service.ValidateObjectData(validCal, methodData); err == nil {
		t.Fatal("METHOD property should be rejected")
	}
	multiUID := []byte(strings.Replace(string(validData), "END:VCALENDAR", "BEGIN:VEVENT\r\nUID:other\r\nDTSTART:20260102T090000Z\r\nEND:VEVENT\r\nEND:VCALENDAR", 1))
	if err := service.ValidateObjectData(validCal, multiUID); err == nil {
		t.Fatal("multiple UIDs should fail validation")
	}
}

func TestDefaultReminders(t *testing.T) {
	service := &Service{}
	ctx := context.Background()
	timed := service.defaultReminders(ctx, 1, false)
	if timed == nil || len(*timed) != 1 || (*timed)[0].MinutesBefore != 10 {
		t.Fatalf("defaultReminders(timed) = %v", timed)
	}
	allDay := service.defaultReminders(ctx, 1, true)
	if allDay == nil || len(*allDay) != 1 || (*allDay)[0].MinutesBefore != 0 {
		t.Fatalf("defaultReminders(all-day) = %v", allDay)
	}
}
