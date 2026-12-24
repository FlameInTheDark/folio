package userprefs

import "testing"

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

func TestAllowedRequiresMasterAndCategory(t *testing.T) {
	settings := Defaults()
	if !settings.Allowed("uploads") || !settings.Allowed("calendar_reminders") {
		t.Fatal("defaults should allow known categories")
	}
	settings.Notifications.Enabled = false
	if settings.Allowed("uploads") {
		t.Fatal("disabled master switch should block categories")
	}
	settings = Defaults()
	settings.Notifications.CalendarChanges = false
	if settings.Allowed("calendar_changes") {
		t.Fatal("disabled category should be blocked")
	}
}
