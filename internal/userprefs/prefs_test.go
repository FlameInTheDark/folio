package userprefs

import (
	"context"
	"testing"
)

func TestParseDefaultsAndPartialSettings(t *testing.T) {
	settings := Parse([]byte(`{"notifications":{"uploads":false},"calendar":{"all_day_notification_time":"08:15"}}`))
	if !settings.Notifications.Enabled || settings.Notifications.Uploads {
		t.Fatalf("notifications = %+v", settings.Notifications)
	}
	if !settings.Notifications.AIIndexing || !settings.Notifications.CalendarReminders {
		t.Fatalf("missing notification defaults: %+v", settings.Notifications)
	}
	if settings.Calendar.AllDayNotificationTime != "08:15" {
		t.Fatalf("all-day time = %q", settings.Calendar.AllDayNotificationTime)
	}
	if len(settings.Calendar.DefaultTimedReminders) == 0 || len(settings.Calendar.DefaultAllDayReminders) == 0 {
		t.Fatalf("missing reminder defaults: %+v", settings.Calendar)
	}
}

func TestParseInvalidAndEmptySettings(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte(""), []byte("not-json")} {
		settings := Parse(raw)
		defaults := Defaults()
		if settings.Notifications != defaults.Notifications || settings.Calendar.AllDayNotificationTime != defaults.Calendar.AllDayNotificationTime {
			t.Fatalf("Parse(%q) = %+v, want defaults", raw, settings)
		}
	}
	settings := Parse([]byte(`{"calendar":{"all_day_notification_time":"   "}}`))
	if settings.Calendar.AllDayNotificationTime != DefaultAllDayNotificationTime {
		t.Fatalf("blank all-day time = %q, want %q", settings.Calendar.AllDayNotificationTime, DefaultAllDayNotificationTime)
	}
}

func TestNormalizeTime(t *testing.T) {
	cases := map[string]string{
		"":             DefaultAllDayNotificationTime,
		"   ":          DefaultAllDayNotificationTime,
		"07:45":        "07:45",
		" 07:45 ":      "07:45",
		"not-a-clock ": "not-a-clock",
	}
	for input, want := range cases {
		if got := NormalizeTime(input); got != want {
			t.Errorf("NormalizeTime(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestAllowedRequiresMasterAndCategory(t *testing.T) {
	settings := Defaults()
	if !settings.Allowed("uploads") || !settings.Allowed("calendar_reminders") {
		t.Fatal("defaults should allow known categories")
	}
	if !settings.Allowed("unknown_category") {
		t.Fatal("unknown categories should be allowed while master switch is on")
	}
	settings.Notifications.Enabled = false
	if settings.Allowed("uploads") || settings.Allowed("unknown_category") {
		t.Fatal("disabled master switch should block categories")
	}
	settings = Defaults()
	settings.Notifications.CalendarChanges = false
	if settings.Allowed("calendar_changes") {
		t.Fatal("disabled category should be blocked")
	}
	for category, field := range map[string]*bool{
		"uploads":            &settings.Notifications.Uploads,
		"sharing":            &settings.Notifications.SharingActivity,
		"ai_indexing":        &settings.Notifications.AIIndexing,
		"calendar_reminders": &settings.Notifications.CalendarReminders,
		"storage":            &settings.Notifications.StorageAlerts,
	} {
		*field = false
		if settings.Allowed(category) {
			t.Errorf("disabled category %q should be blocked", category)
		}
		*field = true
	}
}

func TestNilStoreDefaults(t *testing.T) {
	ctx := context.Background()
	var store *Store
	if got := store.Parsed(ctx, 1); got.Notifications != Defaults().Notifications {
		t.Fatalf("nil store Parsed() = %+v, want defaults", got)
	}
	store.Invalidate(ctx, 1)
	(&Store{}).Invalidate(ctx, 1)
	if got := (&Store{}).Parsed(ctx, 1); got.Notifications != Defaults().Notifications {
		t.Fatalf("unconfigured store Parsed() = %+v, want defaults", got)
	}
}
