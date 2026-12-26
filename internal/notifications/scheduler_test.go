package notifications

import (
	"context"
	"testing"
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
)

func TestReminderTriggerTimeTimed(t *testing.T) {
	item := calendarservice.Occurrence{
		Start:    "2026-12-25T14:30:00+01:00",
		Timezone: "Europe/Budapest",
	}
	got, ok := reminderTriggerTime(item, 30, "09:00")
	if !ok {
		t.Fatal("reminderTriggerTime() not ok")
	}
	want := time.Date(2026, 12, 25, 13, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("reminderTriggerTime() = %v, want %v", got, want)
	}
}

func TestReminderTriggerTimeAllDayUsesConfiguredTime(t *testing.T) {
	item := calendarservice.Occurrence{
		Start:    "2026-12-25",
		AllDay:   true,
		Timezone: "Europe/Budapest",
	}
	got, ok := reminderTriggerTime(item, 0, "08:30")
	if !ok {
		t.Fatal("reminderTriggerTime(day of) not ok")
	}
	want := time.Date(2026, 12, 25, 8, 30, 0, 0, time.FixedZone("CET", 3600))
	if !got.Equal(want) {
		t.Fatalf("day-of trigger = %v, want %v", got, want)
	}
	got, ok = reminderTriggerTime(item, 1440, "08:30")
	if !ok {
		t.Fatal("reminderTriggerTime(day before) not ok")
	}
	want = time.Date(2026, 12, 24, 8, 30, 0, 0, time.FixedZone("CET", 3600))
	if !got.Equal(want) {
		t.Fatalf("day-before trigger = %v, want %v", got, want)
	}
}

func TestReminderWhenTextAndParseClock(t *testing.T) {
	allDay := calendarservice.Occurrence{AllDay: true}
	cases := map[int]string{
		0:    "Today",
		1440: "Tomorrow is the day",
		2880: "In 2 days",
		60:   "All-day event",
	}
	for minutes, want := range cases {
		if got := reminderWhenText(allDay, time.Time{}, minutes); got != want {
			t.Errorf("reminderWhenText(%d) = %q, want %q", minutes, got, want)
		}
	}
	item := calendarservice.Occurrence{
		Start:    "2026-12-25T14:30:00+01:00",
		Timezone: "Europe/Budapest",
	}
	if got := reminderWhenText(item, time.Time{}, 0); got != "Starts at 14:30" {
		t.Fatalf("timed reminderWhenText(0) = %q", got)
	}
	trigger := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	if got, want := reminderWhenText(item, trigger, 30), "Starts Fri, Dec 25 at 14:30"; got != want {
		t.Fatalf("timed reminderWhenText(30) = %q, want %q", got, want)
	}
	invalid := calendarservice.Occurrence{Start: "not-a-time", Timezone: "UTC"}
	if got, want := reminderWhenText(invalid, trigger, 30), "Starts Fri, Dec 25 at 10:00"; got != want {
		t.Fatalf("fallback reminderWhenText() = %q, want %q", got, want)
	}

	clockCases := []struct {
		input     string
		hour, min int
	}{
		{"08:30", 8, 30},
		{" 23:59 ", 23, 59},
		{"bad", 9, 0},
		{"", 9, 0},
	}
	for _, tc := range clockCases {
		hour, minute := parseClock(tc.input)
		if hour != tc.hour || minute != tc.min {
			t.Errorf("parseClock(%q) = %d:%d, want %d:%02d", tc.input, hour, minute, tc.hour, tc.min)
		}
	}
}

func TestReminderTriggerTimeInvalidInputs(t *testing.T) {
	if _, ok := reminderTriggerTime(calendarservice.Occurrence{Start: "not-a-time"}, 10, "09:00"); ok {
		t.Fatal("invalid timed start should not produce trigger")
	}
	if _, ok := reminderTriggerTime(calendarservice.Occurrence{Start: "not-a-date", AllDay: true}, 0, "09:00"); ok {
		t.Fatal("invalid all-day start should not produce trigger")
	}
	got, ok := reminderTriggerTime(calendarservice.Occurrence{
		Start:    "2026-12-25T14:30:00Z",
		Timezone: "Bad/Zone",
	}, 30, "09:00")
	if !ok || !got.Equal(time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)) {
		t.Fatalf("reminderTriggerTime(bad tz) = %v, %v", got, ok)
	}
}

func TestSchedulerRunReturnsWhenUnconfigured(t *testing.T) {
	var nilScheduler *Scheduler
	nilScheduler.Run(context.Background())
	(&Scheduler{}).Run(context.Background())
	scheduler := NewScheduler(nil, nil)
	if scheduler.interval != defaultSchedulerInterval || scheduler.grace != defaultReminderGrace || scheduler.lookahead != defaultReminderLookahead {
		t.Fatalf("unexpected scheduler defaults: %+v", scheduler)
	}
}

func TestHubBroadcastsToAllSubscribers(t *testing.T) {
	hub := NewHub()
	first, cancelFirst := hub.Subscribe(7)
	defer cancelFirst()
	second, cancelSecond := hub.Subscribe(7)
	defer cancelSecond()
	other, cancelOther := hub.Subscribe(8)
	defer cancelOther()
	hub.Publish(7, Event{Name: "notification", Data: map[string]string{"id": "1"}})
	for _, ch := range []<-chan Event{first, second} {
		select {
		case event := <-ch:
			if event.Name != "notification" {
				t.Fatalf("event name = %q", event.Name)
			}
		case <-time.After(time.Second):
			t.Fatal("subscriber did not receive event")
		}
	}
	select {
	case event := <-other:
		t.Fatalf("other user received event: %+v", event)
	default:
	}
}
