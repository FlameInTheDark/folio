package calendar

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var (
	ErrNotFound           = errors.New("calendar not found")
	ErrForbidden          = errors.New("calendar access denied")
	ErrInvalidInput       = errors.New("invalid calendar input")
	ErrConflict           = errors.New("calendar item already exists")
	ErrPreconditionFailed = errors.New("calendar item was changed")
	ErrUIDConflict        = errors.New("calendar item UID already exists")
)

type AccessRole string

const (
	RoleOwner  AccessRole = "owner"
	RoleEditor AccessRole = "editor"
	RoleViewer AccessRole = "viewer"
)

func (r AccessRole) CanWrite() bool {
	return r == RoleOwner || r == RoleEditor
}

func (r AccessRole) CanShare() bool {
	return r == RoleOwner
}

func NormalizeColor(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) == 9 {
		// CalDAV calendar-color often carries an alpha suffix (#rrggbbaa).
		value = value[:7]
	}
	if len(value) != 7 || value[0] != '#' {
		return ""
	}
	for _, c := range value[1:] {
		if !((c >= '0' && c <= '9') || (c >= 'A' && c <= 'F')) {
			return ""
		}
	}
	return strings.ToLower(value)
}

func DefaultPalette(index int) string {
	palette := []string{
		"#c43e0c", "#2563eb", "#059669", "#7c3aed",
		"#db2777", "#d97706", "#0891b2", "#4f46e5",
	}
	if index < 0 {
		index = 0
	}
	return palette[index%len(palette)]
}

type Calendar struct {
	ID             int64           `json:"id,string"`
	OwnerID        int64           `json:"owner_id,string"`
	URIName        string          `json:"uri_name"`
	Name           string          `json:"name"`
	Description    string          `json:"description"`
	Color          string          `json:"color"`
	EffectiveColor string          `json:"effective_color"`
	Timezone       string          `json:"timezone"`
	Transparent    bool            `json:"transparent"`
	IsDefault      bool            `json:"is_default"`
	ChangeSeq      int64           `json:"change_seq"`
	CTag           string          `json:"ctag"`
	DeadProps      json.RawMessage `json:"-"`
	Role           AccessRole      `json:"role"`
	IsOwner        bool            `json:"is_owner"`
	Hidden         bool            `json:"hidden"`
	Position       int32           `json:"position"`
	OwnerName      string          `json:"owner_name"`
	OwnerEmail     string          `json:"owner_email"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type CalendarUpdate struct {
	Name        *string
	Description *string
	Color       *string
	Timezone    *string
	Transparent *bool
}

type CalendarPreferenceUpdate struct {
	Hidden        *bool
	ColorOverride *string
	Position      *int32
}

type ShareItem struct {
	ID         int64     `json:"id,string"`
	CalendarID int64     `json:"calendar_id,string"`
	UserID     int64     `json:"user_id,string"`
	UserName   string    `json:"user_name"`
	UserEmail  string    `json:"user_email"`
	UserAvatar string    `json:"user_avatar,omitempty"`
	Role       string    `json:"role"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type ShareCandidate struct {
	ID     int64  `json:"id,string"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Avatar string `json:"avatar,omitempty"`
}

type ChangeItem struct {
	Seq          int64     `json:"seq"`
	ResourceName string    `json:"resource_name"`
	Action       string    `json:"action"`
	ChangedAt    time.Time `json:"changed_at"`
}

type Reminder struct {
	MinutesBefore int `json:"minutes_before"`
}

type EventObject struct {
	ID            int64
	CalendarID    int64
	ResourceName  string
	UID           string
	ComponentType string
	ICal          string
	ETag          string
	Summary       string
	DTStartUTC    *time.Time
	DTEndUTC      *time.Time
	AllDay        bool
	Recurring     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type EventProjection struct {
	Title        string
	Description  string
	Location     string
	URL          string
	Status       string
	Transparency string
	Visibility   string
	Categories   []string
	Reminders    []Reminder
	RRule        string
	Start        time.Time
	End          time.Time
	AllDay       bool
	Timezone     string
	Recurring    bool
}

type EventDetail struct {
	ID           int64      `json:"id,string"`
	CalendarID   int64      `json:"calendar_id,string"`
	ResourceName string     `json:"resource_name"`
	UID          string     `json:"uid"`
	ETag         string     `json:"etag"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Location     string     `json:"location"`
	URL          string     `json:"url"`
	Status       string     `json:"status"`
	Transparency string     `json:"transparency"`
	Visibility   string     `json:"visibility"`
	Categories   []string   `json:"categories"`
	Reminders    []Reminder `json:"reminders"`
	Start        string     `json:"start"`
	End          string     `json:"end"`
	StartLocal   string     `json:"start_local"`
	EndLocal     string     `json:"end_local"`
	Timezone     string     `json:"timezone"`
	AllDay       bool       `json:"all_day"`
	Recurring    bool       `json:"recurring"`
	RRule        string     `json:"rrule"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type Occurrence struct {
	ID            int64      `json:"id,string"`
	CalendarID    int64      `json:"calendar_id,string"`
	CalendarName  string     `json:"calendar_name"`
	CalendarColor string     `json:"calendar_color"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	Location      string     `json:"location"`
	URL           string     `json:"url"`
	Status        string     `json:"status"`
	Transparency  string     `json:"transparency"`
	Categories    []string   `json:"categories"`
	Reminders     []Reminder `json:"reminders"`
	Start         string     `json:"start"`
	End           string     `json:"end"`
	AllDay        bool       `json:"all_day"`
	Timezone      string     `json:"timezone"`
	Recurring     bool       `json:"recurring"`
	RecurrenceID  string     `json:"recurrence_id,omitempty"`
	Editable      bool       `json:"editable"`
}

type EventPatch struct {
	CalendarID   *int64
	Title        *string
	Description  *string
	Location     *string
	URL          *string
	Status       *string
	Transparency *string
	Visibility   *string
	Categories   *[]string
	Reminders    *[]Reminder
	StartLocal   *string
	EndLocal     *string
	Start        *string
	End          *string
	Timezone     *string
	AllDay       *bool
	RRule        *string
	Scope        string
	RecurrenceID string
}

type ImportResult struct {
	Imported int      `json:"imported"`
	Skipped  int      `json:"skipped"`
	Errors   []string `json:"errors"`
}

type CalendarExportFile struct {
	Name string
	Data []byte
}
