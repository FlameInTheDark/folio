package chatservice

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
	"github.com/firebase/genkit/go/ai"
)

func TestParseCalendarToolTime(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseCalendarToolTime("2026-12-24T15:30", loc, false)
	if err != nil {
		t.Fatalf("parse local time error = %v", err)
	}
	if want := time.Date(2026, 12, 24, 15, 30, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("parsed = %v, want %v", got, want)
	}
	got, err = parseCalendarToolTime("2026-12-24", loc, true)
	if err != nil {
		t.Fatalf("parse end-of-day date error = %v", err)
	}
	if want := time.Date(2026, 12, 25, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("parsed end-of-day = %v, want %v", got, want)
	}
	got, err = parseCalendarToolTime("2026-12-24T15:00:00Z", loc, false)
	if err != nil {
		t.Fatalf("parse RFC3339 error = %v", err)
	}
	if want := time.Date(2026, 12, 24, 16, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("parsed RFC3339 = %v, want %v", got, want)
	}
	if _, err := parseCalendarToolTime("not a date", loc, false); err == nil {
		t.Fatal("invalid date expected error")
	}
}

func TestMatchCalendarQuery(t *testing.T) {
	item := calendarservice.Occurrence{
		Title:        "Quarterly Planning",
		Description:  "Discuss budget with the Berlin team",
		Location:     "Room 4",
		URL:          "https://example.com/budget",
		Categories:   []string{"Work", "Finance"},
		CalendarName: "Work Calendar",
	}
	for _, query := range []string{"planning", "BERLIN budget", "finance", "work calendar"} {
		if !matchCalendarQuery(item, query) {
			t.Fatalf("query %q should match", query)
		}
	}
	if matchCalendarQuery(item, "vacation") {
		t.Fatal("unrelated query should not match")
	}
	if matchCalendarQuery(item, "   ") {
		t.Fatal("empty query should not match")
	}
}

func TestCalendarFreeWindows(t *testing.T) {
	loc := time.UTC
	start := time.Date(2026, 12, 24, 8, 0, 0, 0, loc)
	end := time.Date(2026, 12, 24, 18, 0, 0, 0, loc)
	busy := []calendarBusyInterval{
		{Start: time.Date(2026, 12, 24, 10, 0, 0, 0, loc), End: time.Date(2026, 12, 24, 11, 0, 0, 0, loc)},
		{Start: time.Date(2026, 12, 24, 10, 30, 0, 0, loc), End: time.Date(2026, 12, 24, 12, 0, 0, 0, loc)},
	}
	free := calendarFreeWindows(start, end, loc, "09:00", "17:00", busy)
	want := []calendarBusyInterval{
		{Start: time.Date(2026, 12, 24, 9, 0, 0, 0, loc), End: time.Date(2026, 12, 24, 10, 0, 0, 0, loc)},
		{Start: time.Date(2026, 12, 24, 12, 0, 0, 0, loc), End: time.Date(2026, 12, 24, 17, 0, 0, 0, loc)},
	}
	if len(free) != len(want) {
		t.Fatalf("free = %+v, want %+v", free, want)
	}
	for i := range want {
		if !free[i].Start.Equal(want[i].Start) || !free[i].End.Equal(want[i].End) {
			t.Fatalf("free[%d] = %+v, want %+v", i, free[i], want[i])
		}
	}
	if got := calendarFreeWindows(start, end, loc, "18:00", "09:00", nil); len(got) != 0 {
		t.Fatalf("invalid working hours should return no windows, got %+v", got)
	}
}

func TestConfirmationLifecycle(t *testing.T) {
	svc := &Service{}
	state := newRequestState(1, nil)
	state.turnID = 42
	confirmation := svc.newConfirmation(state, pendingCalendarAction{
		Kind:         "delete_calendar_event",
		Action:       "Delete event",
		Title:        "Interview",
		Detail:       "Personal · 2026-12-25T14:00 – 15:00 · Europe/Berlin",
		EventID:      42,
		CalendarID:   7,
		Scope:        "series",
		RecurrenceID: "",
	})
	if confirmation.Status != "pending" || confirmation.ID == "" {
		t.Fatalf("newConfirmation() = %+v", confirmation)
	}
	if duplicate := svc.newConfirmation(state, pendingCalendarAction{
		Kind: "delete_calendar_event", Action: "Delete event", Title: "Interview", EventID: 42, CalendarID: 7, Scope: "series",
	}); duplicate.ID != confirmation.ID {
		t.Fatalf("duplicate confirmation in same turn = %q, want %q", duplicate.ID, confirmation.ID)
	}
	result := confirmationToolResult(confirmation)
	if required, _ := result["confirmation_required"].(bool); !required {
		t.Fatalf("confirmationToolResult() = %+v", result)
	}
	if instruction, _ := result["instruction"].(string); !strings.Contains(instruction, "Do not ask") {
		t.Fatalf("instruction = %q", instruction)
	}

	if _, err := svc.ResolveConfirmation(context.Background(), 2, confirmation.ID, "cancel"); !errors.Is(err, ErrConfirmationNotFound) {
		t.Fatalf("other user's confirmation error = %v", err)
	}
	cancelled, err := svc.ResolveConfirmation(context.Background(), 1, confirmation.ID, "cancel")
	if err != nil {
		t.Fatalf("cancel error = %v", err)
	}
	if cancelled.Confirmation.Status != "cancelled" || cancelled.Summary != "Cancelled" {
		t.Fatalf("cancel outcome = %+v", cancelled)
	}
	if _, err := svc.ResolveConfirmation(context.Background(), 1, confirmation.ID, "cancel"); !errors.Is(err, ErrConfirmationNotFound) {
		t.Fatalf("consumed confirmation error = %v", err)
	}
}

func TestResolveConfirmationFailureAndExpiry(t *testing.T) {
	svc := &Service{}
	state := newRequestState(1, nil)
	state.turnID = 43
	confirmation := svc.newConfirmation(state, pendingCalendarAction{
		Kind: "delete_calendar_event", Action: "Delete event", Title: "Interview", EventID: 42, CalendarID: 7, Scope: "series",
	})
	outcome, err := svc.ResolveConfirmation(context.Background(), 1, confirmation.ID, "confirm")
	if err != nil {
		t.Fatalf("confirm error = %v", err)
	}
	if outcome.Confirmation.Status != "failed" || outcome.ToolStatus != "error" || !strings.Contains(outcome.Confirmation.Message, "calendar is not available") {
		t.Fatalf("confirm outcome = %+v", outcome)
	}

	expiring := svc.newConfirmation(state, pendingCalendarAction{
		Kind: "delete_calendar", Action: "Delete calendar", Title: "Work", CalendarID: 8,
	})
	svc.pendingMu.Lock()
	svc.confirmations[expiring.ID].CreatedAt = time.Now().Add(-confirmationTTL - time.Second)
	svc.pendingMu.Unlock()
	outcome, err = svc.ResolveConfirmation(context.Background(), 1, expiring.ID, "confirm")
	if err != nil {
		t.Fatalf("expired confirm error = %v", err)
	}
	if outcome.Confirmation.Status != "failed" || !strings.Contains(outcome.Confirmation.Message, "expired") {
		t.Fatalf("expired outcome = %+v", outcome)
	}
}

func TestCalendarEventLink(t *testing.T) {
	if got := calendarEventLink("Interview", 42); got != "[Interview](folio://event/42)" {
		t.Fatalf("calendarEventLink() = %q", got)
	}
	if got := calendarEventLink("Plan [draft]\nreview", 7); got != "[Plan (draft) review](folio://event/7)" {
		t.Fatalf("calendarEventLink() escaped = %q", got)
	}
	if got := calendarEventLink("", 9); got != "[Calendar event](folio://event/9)" {
		t.Fatalf("calendarEventLink() empty = %q", got)
	}
}

func TestToolResponseMetadata(t *testing.T) {
	confirmation := ToolConfirmation{ID: "abc", Status: "pending", Kind: "delete_calendar_event", Action: "Delete event", Title: "Interview"}
	resp := &ai.MultipartToolResponse{Output: map[string]any{
		"confirmation":           confirmation,
		"result_note":            "Calendar event: id=42",
		"confirmation_required":  true,
		"ignored_extra_payloads": true,
	}}
	got, note := toolResponseMetadata(resp)
	if got == nil || got.ID != "abc" || got.Title != "Interview" {
		t.Fatalf("toolResponseMetadata() confirmation = %+v", got)
	}
	if note != "Calendar event: id=42" {
		t.Fatalf("toolResponseMetadata() note = %q", note)
	}
}

func TestToolHistoryNote(t *testing.T) {
	note := toolHistoryNote([]ToolTrace{
		{Name: "list_calendar_events", ResultNote: "Calendar events: id=42 title=\"Interview\""},
		{Name: "delete_calendar_event", ResultNote: ""},
	})
	if !strings.Contains(note, "id=42") || !strings.Contains(note, "reuse these exact IDs") {
		t.Fatalf("toolHistoryNote() = %q", note)
	}
	if got := toolHistoryNote(nil); got != "" {
		t.Fatalf("empty toolHistoryNote() = %q", got)
	}
}

func TestCalendarToolAvailability(t *testing.T) {
	ctx := context.Background()
	if err := (&Service{}).calendarToolAvailable(ctx); err == nil || err.Error() != "calendar is not available" {
		t.Fatalf("nil calendar error = %v", err)
	}
	disabled := &Service{calendar: &calendarservice.Service{}, calendarOn: func(context.Context) bool { return false }}
	if err := disabled.calendarToolAvailable(ctx); err == nil || err.Error() != "calendar is disabled" {
		t.Fatalf("disabled calendar error = %v", err)
	}
	enabled := &Service{calendar: &calendarservice.Service{}, calendarOn: func(context.Context) bool { return true }}
	if err := enabled.calendarToolAvailable(ctx); err != nil {
		t.Fatalf("enabled calendar error = %v", err)
	}
}

func TestResolveChatTimezone(t *testing.T) {
	svc := &Service{}
	name, loc := svc.resolveChatTimezone(context.Background(), 1, "Europe/Berlin")
	if name != "Europe/Berlin" || loc.String() != "Europe/Berlin" {
		t.Fatalf("resolved timezone = %q, %v", name, loc)
	}
	name, loc = svc.resolveChatTimezone(context.Background(), 1, "Not/AZone")
	if name != "UTC" || loc != time.UTC {
		t.Fatalf("invalid timezone fallback = %q, %v", name, loc)
	}
}

func TestSummarizeCalendarToolResponses(t *testing.T) {
	cases := []struct {
		name string
		out  map[string]any
		want string
	}{
		{name: "create_calendar_event", out: map[string]any{"title": "Standup"}, want: `Created "Standup"`},
		{name: "delete_calendar_event", out: map[string]any{"deleted": true, "title": "Standup"}, want: `Deleted "Standup"`},
		{name: "delete_calendar_event", out: map[string]any{"confirmation_required": true}, want: "Waiting for confirmation"},
		{name: "delete_calendar", out: map[string]any{"confirmation_required": true}, want: "Waiting for confirmation"},
		{name: "delete_calendar", out: map[string]any{"deleted": true, "name": "Work"}, want: `Deleted "Work"`},
		{name: "list_calendar_events", out: map[string]any{"items": []any{map[string]any{}, map[string]any{}}}, want: "2 events"},
		{name: "find_free_time", out: map[string]any{"slots": []any{map[string]any{}}}, want: "1 free slot"},
		{name: "list_calendars", out: map[string]any{"items": []any{map[string]any{}}}, want: "1 calendar"},
	}
	for _, tc := range cases {
		resp := &ai.MultipartToolResponse{Output: tc.out}
		if got := summarizeToolResponse(tc.name, resp); got != tc.want {
			t.Fatalf("%s summary = %q, want %q", tc.name, got, tc.want)
		}
	}
}
