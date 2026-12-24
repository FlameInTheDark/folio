package notifications

import (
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
