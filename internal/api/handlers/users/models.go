package users

import (
	"time"

	"github.com/go-ozzo/ozzo-validation/v4"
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
}

func (us UserSettings) Validate() error {
	return validation.ValidateStruct(
		&us,
		validation.Field(&us.Appearance, validation.In("light", "dark", "system"), validation.Required),
		validation.Field(&us.FilesView, validation.In("list", "grid"), validation.Required),
	)
}

type UserSettingsAI struct {
	IncludeSharedFiles   bool `json:"include_shared_files"`
	SaveSearchHistory    bool `json:"save_search_history"`
	IndexFileContent     bool `json:"index_file_content"`
	GenerateDescriptions bool `json:"generate_descriptions"`
	ReingestOnUpdate     bool `json:"reingest_on_update"`
}

type UserSettingsNotifications struct {
	SharingActivity bool `json:"sharing_activity"`
	AIIndexing      bool `json:"ai_indexing"`
	StorageAlerts   bool `json:"storage_alerts"`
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
		SharingActivity: true,
		AIIndexing:      true,
		StorageAlerts:   true,
	},
}
