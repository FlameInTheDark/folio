package users

import (
	"sort"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/database/users"
	validation "github.com/go-ozzo/ozzo-validation/v4"
)

const maxAvatarSize = 256 * 1024
const maxAvatarSide = 512

type RequestUserById struct {
	ID int64 `json:"id,string" uri:"id" swaggertype:"string" example:"7284105190000001024"`
}

type ResponseUser struct {
	ID          int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name        string    `json:"name,omitempty"`
	Avatar      *string   `json:"avatar,omitempty"`
	SystemAdmin bool      `json:"system_admin"`
	MFARequired bool      `json:"mfa_required,omitempty"`
	CreatedAt   time.Time `swaggertype:"string" format:"date-time"`

	// Storage is only filled in for the current user.
	UsedBytes  *int64 `json:"used_bytes,omitempty"`
	QuotaBytes *int64 `json:"quota_bytes,omitempty"`
}

type ResponseUserById struct {
	ResponseUser
}

func responseUser(user users.User) ResponseUser {
	return ResponseUser{
		ID:          user.ID,
		Name:        user.Name,
		Avatar:      user.Avatar,
		SystemAdmin: user.SystemAdmin,
		CreatedAt:   user.CreatedAt.Time,
	}
}

type RequestUpdateUserProfile struct {
	Name *string `json:"name"`
}

type UploadAvatarRequest struct {
	Avatar string `json:"avatar" binding:"required" format:"binary"`
}

type ResponseUserSettings struct {
	Settings UserSettings `json:"settings"`
	Version  int32        `json:"version"`
}

type RequestUserSettings struct {
	Settings UserSettings `json:"settings"`
}

type UserSettings struct {
	Appearance    string                    `json:"appearance" enum:"light,dark,system" example:"light"`
	FilesView     string                    `json:"files_view" enum:"list,grid" example:"list"`
	RecentFiles   bool                      `json:"recent_files"`
	AI            UserSettingsAI            `json:"ai"`
	Notifications UserSettingsNotifications `json:"notifications"`
	Calendar      UserSettingsCalendar      `json:"calendar"`
}

func (us UserSettings) Validate() error {
	if _, err := time.Parse("15:04", strings.TrimSpace(us.Calendar.AllDayNotificationTime)); err != nil {
		return validation.Errors{"calendar": validation.NewError("invalid_time", "all-day notification time must use HH:MM")}
	}
	for _, list := range [][]int{us.Calendar.DefaultTimedReminders, us.Calendar.DefaultAllDayReminders} {
		for _, minutes := range list {
			if minutes < 0 || minutes > 60*24*31 {
				return validation.Errors{"calendar": validation.NewError("invalid_reminder", "reminder offset must be between 0 and 44640 minutes")}
			}
		}
	}
	return validation.ValidateStruct(
		&us,
		validation.Field(&us.Appearance, validation.In("light", "dark", "system"), validation.Required),
		validation.Field(&us.FilesView, validation.In("list", "grid"), validation.Required),
	)
}

func (us UserSettings) Normalize() UserSettings {
	us.Calendar.AllDayNotificationTime = strings.TrimSpace(us.Calendar.AllDayNotificationTime)
	if us.Calendar.AllDayNotificationTime == "" {
		us.Calendar.AllDayNotificationTime = "09:00"
	}
	if us.Calendar.DefaultTimedReminders == nil {
		us.Calendar.DefaultTimedReminders = []int{10}
	}
	if us.Calendar.DefaultAllDayReminders == nil {
		us.Calendar.DefaultAllDayReminders = []int{0}
	}
	us.Calendar.DefaultTimedReminders = normalizeReminderOffsets(us.Calendar.DefaultTimedReminders)
	us.Calendar.DefaultAllDayReminders = normalizeReminderOffsets(us.Calendar.DefaultAllDayReminders)
	return us
}

func normalizeReminderOffsets(values []int) []int {
	seen := make(map[int]bool, len(values))
	out := make([]int, 0, len(values))
	for _, value := range values {
		if value < 0 || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Ints(out)
	return out
}

type UserSettingsAI struct {
	IncludeSharedFiles   bool `json:"include_shared_files"`
	SaveSearchHistory    bool `json:"save_search_history"`
	IndexFileContent     bool `json:"index_file_content"`
	GenerateDescriptions bool `json:"generate_descriptions"`
	ReingestOnUpdate     bool `json:"reingest_on_update"`
}

type UserSettingsNotifications struct {
	Enabled           bool `json:"enabled"`
	Uploads           bool `json:"uploads"`
	SharingActivity   bool `json:"sharing_activity"`
	AIIndexing        bool `json:"ai_indexing"`
	CalendarReminders bool `json:"calendar_reminders"`
	CalendarChanges   bool `json:"calendar_changes"`
	StorageAlerts     bool `json:"storage_alerts"`
}

type UserSettingsCalendar struct {
	AllDayNotificationTime string `json:"all_day_notification_time" example:"09:00"`
	DefaultTimedReminders  []int  `json:"default_timed_reminders"`
	DefaultAllDayReminders []int  `json:"default_all_day_reminders"`
}

var defaultSettings = UserSettings{
	Appearance:  "light",
	FilesView:   "list",
	RecentFiles: true,
	AI: UserSettingsAI{
		IncludeSharedFiles: true,
		SaveSearchHistory:  true,
		IndexFileContent:   false,
	},
	Notifications: UserSettingsNotifications{
		Enabled:           true,
		Uploads:           true,
		SharingActivity:   true,
		AIIndexing:        true,
		CalendarReminders: true,
		CalendarChanges:   true,
		StorageAlerts:     true,
	},
	Calendar: UserSettingsCalendar{
		AllDayNotificationTime: "09:00",
		DefaultTimedReminders:  []int{10},
		DefaultAllDayReminders: []int{0},
	},
}
