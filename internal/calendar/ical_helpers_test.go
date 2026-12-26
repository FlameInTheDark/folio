package calendar

import (
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
)

func TestValidateTimezone(t *testing.T) {
	tz, loc, err := validateTimezone("")
	if err != nil || tz != "UTC" || loc != time.UTC {
		t.Fatalf("validateTimezone(empty) = %q, %v, %v", tz, loc, err)
	}
	tz, loc, err = validateTimezone(" Europe/Berlin ")
	if err != nil || tz != "Europe/Berlin" || loc == nil {
		t.Fatalf("validateTimezone(Berlin) = %q, %v, %v", tz, loc, err)
	}
	if _, _, err := validateTimezone("Mars/Olympus"); err == nil {
		t.Fatal("expected invalid timezone error")
	}
}

func TestNormalizeAndMatchETag(t *testing.T) {
	cases := map[string]string{
		"":        "",
		"  ":      "",
		"*":       "*",
		`"abc"`:   "abc",
		`W/"abc"`: "abc",
		`w/"abc"`: "abc",
		"  abc  ": "abc",
		`""`:      "",
	}
	for input, want := range cases {
		if got := normalizeETag(input); got != want {
			t.Errorf("normalizeETag(%q) = %q, want %q", input, got, want)
		}
	}
	if !etagMatches("", `"v1"`) || !etagMatches("*", `"v1"`) {
		t.Fatal("empty or wildcard If-Match should match")
	}
	if !etagMatches(`"v1"`, "v1") || !etagMatches(`W/"v1"`, `"v1"`) {
		t.Fatal("matching ETags should match")
	}
	if !etagMatches(`"v0", "v1"`, `"v1"`) {
		t.Fatal("comma-separated list should match")
	}
	if etagMatches(`"v0", "v2"`, `"v1"`) {
		t.Fatal("non-matching list should not match")
	}
}

func TestParseICalDuration(t *testing.T) {
	valid := map[string]time.Duration{
		"P1D":         24 * time.Hour,
		"P1W":         7 * 24 * time.Hour,
		"+P1DT2H3M4S": 26*time.Hour + 3*time.Minute + 4*time.Second,
		"-PT15M":      -15 * time.Minute,
		"PT1H30M":     90 * time.Minute,
		"P2DT":        48 * time.Hour,
	}
	for input, want := range valid {
		got, err := parseICalDuration(input)
		if err != nil || got != want {
			t.Errorf("parseICalDuration(%q) = %v, %v; want %v", input, got, err, want)
		}
	}
	for _, input := range []string{"", "P1X", "1D", "P1H", "PT1X", "P-1D"} {
		if _, err := parseICalDuration(input); err == nil {
			t.Errorf("parseICalDuration(%q) = nil error, want error", input)
		}
	}
}

func TestFormatReminderTrigger(t *testing.T) {
	cases := map[int]string{
		-10:  "PT0S",
		0:    "PT0S",
		1:    "-PT1M",
		60:   "-PT1H",
		90:   "-PT90M",
		1440: "-P1D",
		2880: "-P2D",
	}
	for minutes, want := range cases {
		if got := formatReminderTrigger(minutes); got != want {
			t.Errorf("formatReminderTrigger(%d) = %q, want %q", minutes, got, want)
		}
	}
	for _, input := range []string{"", "nope", "P1X"} {
		if _, ok := parseReminderTrigger(input); ok {
			t.Errorf("parseReminderTrigger(%q) should fail", input)
		}
	}
}

func TestValidateRRuleValue(t *testing.T) {
	for _, input := range []string{"", "FREQ=DAILY;COUNT=2", "RRULE:FREQ=WEEKLY;BYDAY=MO,WE", "FREQ=MONTHLY;INTERVAL=2"} {
		if err := validateRRuleValue(input); err != nil {
			t.Errorf("validateRRuleValue(%q) = %v, want nil", input, err)
		}
	}
	for _, input := range []string{"FREQ=NOPE", "COUNT=abc"} {
		if err := validateRRuleValue(input); err == nil {
			t.Errorf("validateRRuleValue(%q) = nil, want error", input)
		}
	}
}

func TestUntilIsDate(t *testing.T) {
	if !untilIsDate("FREQ=DAILY;UNTIL=20260103") {
		t.Fatal("date-only UNTIL should be detected")
	}
	if untilIsDate("FREQ=DAILY;UNTIL=20260103T000000Z") {
		t.Fatal("date-time UNTIL should not be treated as date-only")
	}
	if untilIsDate("FREQ=DAILY") {
		t.Fatal("rule without UNTIL should return false")
	}
}

func TestLocalDateTimeFormattingAndParsing(t *testing.T) {
	loc := locationFor("Europe/Berlin")
	value := time.Date(2026, 1, 2, 15, 4, 5, 0, loc)
	if got := formatLocalDateTime(value, true); got != "2026-01-02" {
		t.Fatalf("formatLocalDateTime(all-day) = %q", got)
	}
	if got := formatLocalDateTime(value, false); got != "2026-01-02T15:04" {
		t.Fatalf("formatLocalDateTime(timed) = %q", got)
	}
	if got := formatEventTime(value, true); got != "2026-01-02" {
		t.Fatalf("formatEventTime(all-day) = %q", got)
	}
	if got := formatEventTime(value, false); got != value.Format(time.RFC3339) {
		t.Fatalf("formatEventTime(timed) = %q", got)
	}

	allDay, err := parseLocalDateTime("2026-01-02", true, loc)
	if err != nil || allDay.Format("2006-01-02") != "2026-01-02" || allDay.Location() != loc {
		t.Fatalf("parseLocalDateTime(all-day) = %v, %v", allDay, err)
	}
	allDayFromDateTime, err := parseLocalDateTime("2026-01-02T23:30", true, loc)
	if err != nil || allDayFromDateTime.Format("2006-01-02") != "2026-01-02" {
		t.Fatalf("parseLocalDateTime(all-day with time) = %v, %v", allDayFromDateTime, err)
	}
	for _, input := range []string{"2026-01-02T15:04:05", "2026-01-02T15:04", "2026-01-02 15:04"} {
		parsed, err := parseLocalDateTime(input, false, loc)
		if err != nil || parsed.Year() != 2026 || parsed.Hour() != 15 || parsed.Minute() != 4 {
			t.Errorf("parseLocalDateTime(%q) = %v, %v", input, parsed, err)
		}
	}
	withOffset := "2026-01-02T15:04:00+01:00"
	parsed, err := parseLocalDateTime(withOffset, false, loc)
	if err != nil || parsed.Hour() != 15 {
		t.Fatalf("parseLocalDateTime(RFC3339) = %v, %v", parsed, err)
	}
	for _, tc := range []struct {
		value  string
		allDay bool
	}{
		{"", false},
		{"nope", false},
		{"2026-13-40", true},
	} {
		if _, err := parseLocalDateTime(tc.value, tc.allDay, loc); err == nil {
			t.Errorf("parseLocalDateTime(%q, %v) = nil error, want error", tc.value, tc.allDay)
		}
	}
}

func TestCalendarEncodingAndStripMethod(t *testing.T) {
	data := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Test//EN\r\nMETHOD:REQUEST\r\n" +
		"BEGIN:VEVENT\r\nUID:u1\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260101T090000Z\r\nDTEND:20260101T100000Z\r\nSUMMARY:Test\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	cal, err := parseCalendarData(data)
	if err != nil {
		t.Fatalf("parseCalendarData() error = %v", err)
	}
	if cal.Props.Get(ical.PropMethod) == nil {
		t.Fatal("expected METHOD property before stripping")
	}
	stripMethodFromImport(cal)
	if cal.Props.Get(ical.PropMethod) != nil {
		t.Fatal("METHOD property was not stripped")
	}
	encoded, err := encodeCalendarData(cal)
	if err != nil {
		t.Fatalf("encodeCalendarData() error = %v", err)
	}
	if strings.Contains(string(encoded), "METHOD:") {
		t.Fatal("encoded calendar should not contain METHOD")
	}
	if _, err := parseCalendarData(encoded); err != nil {
		t.Fatalf("re-parse encoded calendar error = %v", err)
	}
	if _, err := parseCalendarData([]byte("   ")); err == nil {
		t.Fatal("empty calendar data should fail")
	}
	if _, err := parseCalendarData([]byte("BEGIN:NOTACALENDAR\r\nEND:NOTACALENDAR\r\n")); err == nil {
		t.Fatal("non-VCALENDAR data should fail")
	}
}

func TestEventEndAndOverrideID(t *testing.T) {
	obj, cal := seriesObject(t, "UTC", "DTSTART:20260101T090000Z", "DURATION:PT1H30M")
	parsed, err := parseCalendarData([]byte(obj.ICal))
	if err != nil {
		t.Fatalf("parseCalendarData() error = %v", err)
	}
	event := eventComponents(parsed)[0]
	start, allDay, err := eventStart(event, locationFor(cal.Timezone))
	if err != nil || allDay {
		t.Fatalf("eventStart() = %v, %v, %v", start, allDay, err)
	}
	end, err := eventEnd(event, start, allDay, locationFor(cal.Timezone))
	if err != nil || end.Sub(start) != 90*time.Minute {
		t.Fatalf("eventEnd(DURATION) = %v, %v", end, err)
	}

	allDayObj, allDayCal := seriesObject(t, "UTC", "DTSTART;VALUE=DATE:20260101")
	parsed, err = parseCalendarData([]byte(allDayObj.ICal))
	if err != nil {
		t.Fatalf("parseCalendarData(all-day) error = %v", err)
	}
	event = eventComponents(parsed)[0]
	start, allDay, err = eventStart(event, locationFor(allDayCal.Timezone))
	if err != nil || !allDay {
		t.Fatalf("eventStart(all-day) = %v, %v, %v", start, allDay, err)
	}
	end, err = eventEnd(event, start, allDay, locationFor(allDayCal.Timezone))
	if err != nil || end.Sub(start) != 24*time.Hour {
		t.Fatalf("eventEnd(all-day) = %v, %v", end, err)
	}

	timedObj, _ := seriesObject(t, "UTC", "DTSTART:20260101T090000Z")
	parsed, err = parseCalendarData([]byte(timedObj.ICal))
	if err != nil {
		t.Fatalf("parseCalendarData(timed) error = %v", err)
	}
	event = eventComponents(parsed)[0]
	start, allDay, err = eventStart(event, time.UTC)
	if err != nil || allDay {
		t.Fatalf("eventStart(timed) = %v, %v, %v", start, allDay, err)
	}
	end, err = eventEnd(event, start, allDay, time.UTC)
	if err != nil || !end.Equal(start) {
		t.Fatalf("eventEnd(default) = %v, %v, want %v", end, err, start)
	}

	if _, err := eventEnd(event, start, allDay, time.UTC); err != nil {
		t.Fatalf("eventEnd() without end/duration error = %v", err)
	}

	badDuration := ical.NewComponent(ical.CompEvent)
	prop := ical.NewProp("DURATION")
	prop.Value = "nope"
	badDuration.Props.Set(prop)
	if _, err := eventEnd(badDuration, start, false, time.UTC); err == nil {
		t.Fatal("invalid DURATION should fail")
	}
	if _, _, err := parseOverrideID(badDuration, time.UTC); err == nil {
		t.Fatal("missing RECURRENCE-ID should fail")
	}
	override := ical.NewComponent(ical.CompEvent)
	recProp := ical.NewProp(ical.PropRecurrenceID)
	recProp.Value = "20260102T090000Z"
	override.Props.Set(recProp)
	overrideTime, overrideAllDay, err := parseOverrideID(override, time.UTC)
	if err != nil || overrideAllDay || overrideTime.UTC().Format(time.RFC3339) != "2026-01-02T09:00:00Z" {
		t.Fatalf("parseOverrideID() = %v, %v, %v", overrideTime, overrideAllDay, err)
	}
	allDayOverride := ical.NewComponent(ical.CompEvent)
	recProp = ical.NewProp(ical.PropRecurrenceID)
	recProp.Value = "20260102"
	recProp.SetValueType(ical.ValueDate)
	allDayOverride.Props.Set(recProp)
	overrideTime, overrideAllDay, err = parseOverrideID(allDayOverride, time.UTC)
	if err != nil || !overrideAllDay || overrideTime.Format("2006-01-02") != "2026-01-02" {
		t.Fatalf("parseOverrideID(all-day) = %v, %v, %v", overrideTime, overrideAllDay, err)
	}
}
