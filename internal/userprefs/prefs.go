package userprefs

import (
	"encoding/json"
	"strings"
)

const DefaultAllDayNotificationTime = "09:00"

var DefaultTimedReminders = []int{10}
var DefaultAllDayReminders = []int{0}

type Notifications struct {
	Enabled           bool `json:"enabled"`
	Uploads           bool `json:"uploads"`
	SharingActivity   bool `json:"sharing_activity"`
	AIIndexing        bool `json:"ai_indexing"`
	CalendarReminders bool `json:"calendar_reminders"`
	CalendarChanges   bool `json:"calendar_changes"`
	StorageAlerts     bool `json:"storage_alerts"`
}

type Calendar struct {
	AllDayNotificationTime string `json:"all_day_notification_time"`
	DefaultTimedReminders  []int  `json:"default_timed_reminders"`
	DefaultAllDayReminders []int  `json:"default_all_day_reminders"`
}

type Settings struct {
	Notifications Notifications `json:"notifications"`
	Calendar      Calendar      `json:"calendar"`
}

func Defaults() Settings {
	return Settings{
		Notifications: Notifications{
			Enabled:           true,
			Uploads:           true,
			SharingActivity:   true,
			AIIndexing:        true,
			CalendarReminders: true,
			CalendarChanges:   true,
			StorageAlerts:     true,
		},
		Calendar: Calendar{
			AllDayNotificationTime: DefaultAllDayNotificationTime,
			DefaultTimedReminders:  append([]int(nil), DefaultTimedReminders...),
			DefaultAllDayReminders: append([]int(nil), DefaultAllDayReminders...),
		},
	}
}

func Parse(raw []byte) Settings {
	settings := Defaults()
	if len(raw) == 0 {
		return settings
	}
	_ = json.Unmarshal(raw, &settings)
	settings.Calendar.AllDayNotificationTime = NormalizeTime(settings.Calendar.AllDayNotificationTime)
	return settings
}

func NormalizeTime(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return DefaultAllDayNotificationTime
	}
	return value
}

func (s Settings) Allowed(category string) bool {
	if !s.Notifications.Enabled {
		return false
	}
	switch category {
	case "uploads":
		return s.Notifications.Uploads
	case "sharing":
		return s.Notifications.SharingActivity
	case "ai_indexing":
		return s.Notifications.AIIndexing
	case "calendar_reminders":
		return s.Notifications.CalendarReminders
	case "calendar_changes":
		return s.Notifications.CalendarChanges
	case "storage":
		return s.Notifications.StorageAlerts
	default:
		return true
	}
}
