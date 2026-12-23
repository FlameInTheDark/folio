package calendar

import (
	"strings"
	"testing"
	"time"
)

func TestParseAndExpandRecurringEvent(t *testing.T) {
	data := []byte("BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"PRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:test-series\r\n" +
		"DTSTART;TZID=Europe/Berlin:20260101T090000\r\n" +
		"DTEND;TZID=Europe/Berlin:20260101T100000\r\n" +
		"RRULE:FREQ=DAILY;COUNT=3\r\n" +
		"SUMMARY:Standup\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n")
	cal, err := parseCalendarData(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	meta, _, err := inspectCalendar(cal, "UTC", true)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if meta.UID != "test-series" || !meta.Recurring || meta.AllDay {
		t.Fatalf("unexpected meta: %+v", meta)
	}
	obj := EventObject{
		ID: 42, CalendarID: 7, UID: meta.UID, ICal: string(data), ETag: etagForData(data),
		Summary: meta.Summary, DTStartUTC: meta.DTStartUTC, DTEndUTC: meta.DTEndUTC,
		AllDay: meta.AllDay, Recurring: meta.Recurring,
	}
	calendar := Calendar{ID: 7, Name: "Work", EffectiveColor: "#2563eb", Timezone: "UTC", Role: RoleOwner}
	start := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	occurrences, err := expandObject(obj, calendar, start, end, true)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if len(occurrences) != 3 {
		t.Fatalf("occurrences = %d, want 3: %+v", len(occurrences), occurrences)
	}
	if occurrences[0].Title != "Standup" || occurrences[0].RecurrenceID == "" || !occurrences[0].Editable {
		t.Fatalf("unexpected occurrence: %+v", occurrences[0])
	}
	if occurrences[0].Start != "2026-01-01T09:00:00+01:00" {
		t.Fatalf("first occurrence start = %q", occurrences[0].Start)
	}
}

func TestExpandAllDayEventWithExDate(t *testing.T) {
	data := []byte("BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"PRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:test-day\r\n" +
		"DTSTART;VALUE=DATE:20260110\r\n" +
		"DTEND;VALUE=DATE:20260111\r\n" +
		"RRULE:FREQ=DAILY;COUNT=3\r\n" +
		"EXDATE;VALUE=DATE:20260111\r\n" +
		"SUMMARY:Holiday\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n")
	cal, err := parseCalendarData(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	meta, _, err := inspectCalendar(cal, "Europe/Berlin", true)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if !meta.AllDay || !meta.Recurring {
		t.Fatalf("unexpected meta: %+v", meta)
	}
	obj := EventObject{ID: 1, CalendarID: 2, UID: meta.UID, ICal: string(data), Recurring: true}
	calendar := Calendar{ID: 2, Name: "Home", EffectiveColor: "#059669", Timezone: "Europe/Berlin", Role: RoleViewer}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	occurrences, err := expandObject(obj, calendar, start, end, false)
	if err != nil {
		t.Fatalf("expand: %v", err)
	}
	if len(occurrences) != 2 {
		t.Fatalf("occurrences = %d, want 2: %+v", len(occurrences), occurrences)
	}
	if occurrences[0].Start != "2026-01-10" || occurrences[0].End != "2026-01-11" || !occurrences[0].AllDay {
		t.Fatalf("unexpected all-day occurrence: %+v", occurrences[0])
	}
	if occurrences[0].Editable {
		t.Fatal("viewer occurrence should not be editable")
	}
}

func TestInspectCalendarRejectsMultipleUIDs(t *testing.T) {
	data := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:a\r\nDTSTART:20260101T090000Z\r\nDTEND:20260101T100000Z\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:b\r\nDTSTART:20260101T110000Z\r\nDTEND:20260101T120000Z\r\nEND:VEVENT\r\n" +
		"END:VCALENDAR\r\n")
	cal, err := parseCalendarData(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if _, _, err := inspectCalendar(cal, "UTC", true); err == nil {
		t.Fatal("expected multiple UID validation error")
	}
}

func TestParseReminderDuration(t *testing.T) {
	cases := map[string]int{"-PT15M": 15, "-PT1H": 60, "-P1D": 1440, "-PT1H30M": 90, "PT5M": 5}
	for input, want := range cases {
		got, ok := parseReminderTrigger(input)
		if !ok || got != want {
			t.Fatalf("parseReminderTrigger(%q) = %d, %v; want %d, true", input, got, ok, want)
		}
	}
}

func seriesObject(t *testing.T, tz string, lines ...string) (EventObject, Calendar) {
	t.Helper()
	data := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nBEGIN:VEVENT\r\nUID:series\r\nSUMMARY:Series\r\n" +
		strings.Join(lines, "\r\n") + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	return EventObject{ID: 1, CalendarID: 2, UID: "series", ICal: data, Recurring: true},
		Calendar{ID: 2, Name: "Work", Timezone: tz, Role: RoleOwner}
}

func TestEventURLIsRead(t *testing.T) {
	obj, cal := seriesObject(t, "UTC", "DTSTART:20260101T090000Z", "DTEND:20260101T100000Z", "URL:https://example.com/call")
	detail, err := eventDetailFromObject(obj, cal)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if detail.URL != "https://example.com/call" {
		t.Fatalf("url = %q", detail.URL)
	}
}

func TestDateOnlyUntilIncludesLastDay(t *testing.T) {
	cases := map[string][]string{
		"timed event":               {"DTSTART;TZID=Europe/Berlin:20260101T090000", "DTEND;TZID=Europe/Berlin:20260101T100000"},
		"all-day west of Greenwich": {"DTSTART;VALUE=DATE:20260101", "DTEND;VALUE=DATE:20260102"},
	}
	for name, times := range cases {
		obj, cal := seriesObject(t, "America/New_York", append(times, "RRULE:FREQ=DAILY;UNTIL=20260103")...)
		start := time.Date(2025, 12, 25, 0, 0, 0, 0, time.UTC)
		occurrences, err := expandObject(obj, cal, start, start.AddDate(0, 1, 0), true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(occurrences) != 3 {
			t.Errorf("%s: occurrences = %d, want 3", name, len(occurrences))
		}
	}
}

func TestRemainingRule(t *testing.T) {
	cases := map[string]string{
		"FREQ=DAILY;COUNT=6":        "FREQ=DAILY;COUNT=3",
		"FREQ=DAILY;UNTIL=20260106": "FREQ=DAILY;UNTIL=20260106",
		"FREQ=DAILY":                "FREQ=DAILY",
	}
	loc := locationFor("Europe/Berlin")
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, loc)
	for rule, want := range cases {
		obj, _ := seriesObject(t, "UTC", "DTSTART;TZID=Europe/Berlin:20260101T090000", "RRULE:"+rule)
		cal, err := parseCalendarData([]byte(obj.ICal))
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		got, err := remainingRule(eventComponents(cal)[0], start.AddDate(0, 0, 3), loc, start)
		if err != nil {
			t.Fatalf("remainingRule(%q): %v", rule, err)
		}
		if got != want {
			t.Errorf("remainingRule(%q) = %q, want %q", rule, got, want)
		}
	}
}
