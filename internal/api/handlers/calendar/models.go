package calendar

import (
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
)

type ResponseCalendarStatus struct {
	Enabled   bool   `json:"enabled"`
	CalDAVURL string `json:"caldav_url"`
	BaseURL   string `json:"base_url"`
}

type RequestCalendar struct {
	Name        *string `json:"name" example:"Work"`
	Description *string `json:"description" example:"Team calendar"`
	Color       *string `json:"color" example:"#2563eb"`
	Timezone    *string `json:"timezone" example:"Europe/Berlin"`
	Transparent *bool   `json:"transparent"`
}

type CalendarItem struct {
	ID             int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	OwnerID        int64     `json:"owner_id,string" swaggertype:"string" example:"7284105190000001024"`
	URIName        string    `json:"uri_name" example:"personal"`
	Name           string    `json:"name" example:"Personal"`
	Description    string    `json:"description"`
	Color          string    `json:"color" example:"#2563eb"`
	EffectiveColor string    `json:"effective_color" example:"#2563eb"`
	Timezone       string    `json:"timezone" example:"Europe/Berlin"`
	Transparent    bool      `json:"transparent"`
	IsDefault      bool      `json:"is_default"`
	ChangeSeq      int64     `json:"change_seq"`
	CTag           string    `json:"ctag"`
	Role           string    `json:"role" enums:"owner,editor,viewer" example:"owner"`
	IsOwner        bool      `json:"is_owner"`
	Hidden         bool      `json:"hidden"`
	Position       int32     `json:"position"`
	OwnerName      string    `json:"owner_name"`
	OwnerEmail     string    `json:"owner_email"`
	CreatedAt      time.Time `json:"created_at" swaggertype:"string" format:"date-time"`
	UpdatedAt      time.Time `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type ResponseCalendars struct {
	Items []CalendarItem `json:"items"`
}

type RequestShare struct {
	Email string `json:"email" example:"colleague@example.com"`
	Role  string `json:"role" enums:"viewer,editor" example:"viewer"`
}

type RequestUpdateShare struct {
	Role string `json:"role" enums:"viewer,editor" example:"viewer"`
}

type RequestPreference struct {
	Hidden        *bool   `json:"hidden"`
	ColorOverride *string `json:"color_override" example:"#2563eb"`
	Position      *int32  `json:"position"`
}

type ShareItem struct {
	ID         int64     `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	CalendarID int64     `json:"calendar_id,string" swaggertype:"string" example:"7284105190000001024"`
	UserID     int64     `json:"user_id,string" swaggertype:"string" example:"7284105190000001024"`
	UserName   string    `json:"user_name"`
	UserEmail  string    `json:"user_email"`
	UserAvatar string    `json:"user_avatar,omitempty"`
	Role       string    `json:"role" enums:"viewer,editor" example:"viewer"`
	CreatedAt  time.Time `json:"created_at" swaggertype:"string" format:"date-time"`
	UpdatedAt  time.Time `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type ResponseShares struct {
	Items []ShareItem `json:"items"`
}

type ShareCandidate struct {
	ID     int64  `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Avatar string `json:"avatar,omitempty"`
}

type ResponseShareCandidates struct {
	Items []ShareCandidate `json:"items"`
}

type Reminder struct {
	MinutesBefore int `json:"minutes_before" example:"15"`
}

type EventOccurrence struct {
	ID            int64      `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	CalendarID    int64      `json:"calendar_id,string" swaggertype:"string" example:"7284105190000001024"`
	CalendarName  string     `json:"calendar_name"`
	CalendarColor string     `json:"calendar_color"`
	Title         string     `json:"title"`
	Description   string     `json:"description"`
	Location      string     `json:"location"`
	URL           string     `json:"url"`
	Status        string     `json:"status" enums:"CONFIRMED,TENTATIVE,CANCELLED"`
	Transparency  string     `json:"transparency" enums:"OPAQUE,TRANSPARENT"`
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

type ResponseEvents struct {
	Items []EventOccurrence `json:"items"`
}

type EventDetail struct {
	ID           int64      `json:"id,string" swaggertype:"string" example:"7284105190000001024"`
	CalendarID   int64      `json:"calendar_id,string" swaggertype:"string" example:"7284105190000001024"`
	ResourceName string     `json:"resource_name"`
	UID          string     `json:"uid"`
	ETag         string     `json:"etag"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Location     string     `json:"location"`
	URL          string     `json:"url"`
	Status       string     `json:"status" enums:"CONFIRMED,TENTATIVE,CANCELLED"`
	Transparency string     `json:"transparency" enums:"OPAQUE,TRANSPARENT"`
	Visibility   string     `json:"visibility" enums:"PUBLIC,PRIVATE"`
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
	UpdatedAt    time.Time  `json:"updated_at" swaggertype:"string" format:"date-time"`
}

type RequestEvent struct {
	CalendarID   int64       `json:"calendar_id,string" swaggertype:"string" example:"7284105190000001024"`
	Title        *string     `json:"title"`
	Description  *string     `json:"description"`
	Location     *string     `json:"location"`
	URL          *string     `json:"url"`
	Status       *string     `json:"status" enums:"CONFIRMED,TENTATIVE,CANCELLED"`
	Transparency *string     `json:"transparency" enums:"OPAQUE,TRANSPARENT"`
	Visibility   *string     `json:"visibility" enums:"PUBLIC,PRIVATE"`
	Categories   *[]string   `json:"categories"`
	Reminders    *[]Reminder `json:"reminders"`
	StartLocal   *string     `json:"start_local" example:"2026-12-23T09:00"`
	EndLocal     *string     `json:"end_local" example:"2026-12-23T10:00"`
	Start        *string     `json:"start"`
	End          *string     `json:"end"`
	Timezone     *string     `json:"timezone" example:"Europe/Berlin"`
	AllDay       *bool       `json:"all_day"`
	RRule        *string     `json:"rrule" example:"FREQ=WEEKLY;BYDAY=MO,WE,FR"`
	Scope        string      `json:"scope" enums:"series,occurrence,following"`
	RecurrenceID string      `json:"recurrence_id"`
}

type ImportResult struct {
	Imported int      `json:"imported"`
	Skipped  int      `json:"skipped"`
	Errors   []string `json:"errors"`
}

func (r RequestEvent) patch() calendarservice.EventPatch {
	var calendarID *int64
	if r.CalendarID != 0 {
		id := r.CalendarID
		calendarID = &id
	}
	return calendarservice.EventPatch{
		CalendarID:   calendarID,
		Title:        r.Title,
		Description:  r.Description,
		Location:     r.Location,
		URL:          r.URL,
		Status:       r.Status,
		Transparency: r.Transparency,
		Visibility:   r.Visibility,
		Categories:   r.Categories,
		Reminders:    remindersToService(r.Reminders),
		StartLocal:   r.StartLocal,
		EndLocal:     r.EndLocal,
		Start:        r.Start,
		End:          r.End,
		Timezone:     r.Timezone,
		AllDay:       r.AllDay,
		RRule:        r.RRule,
		Scope:        r.Scope,
		RecurrenceID: r.RecurrenceID,
	}
}

func calendarFromService(item calendarservice.Calendar) CalendarItem {
	return CalendarItem{
		ID:             item.ID,
		OwnerID:        item.OwnerID,
		URIName:        item.URIName,
		Name:           item.Name,
		Description:    item.Description,
		Color:          item.Color,
		EffectiveColor: item.EffectiveColor,
		Timezone:       item.Timezone,
		Transparent:    item.Transparent,
		IsDefault:      item.IsDefault,
		ChangeSeq:      item.ChangeSeq,
		CTag:           item.CTag,
		Role:           string(item.Role),
		IsOwner:        item.IsOwner,
		Hidden:         item.Hidden,
		Position:       item.Position,
		OwnerName:      item.OwnerName,
		OwnerEmail:     item.OwnerEmail,
		CreatedAt:      item.CreatedAt,
		UpdatedAt:      item.UpdatedAt,
	}
}

func calendarsFromService(items []calendarservice.Calendar) []CalendarItem {
	out := make([]CalendarItem, 0, len(items))
	for _, item := range items {
		out = append(out, calendarFromService(item))
	}
	return out
}

func shareFromService(item calendarservice.ShareItem) ShareItem {
	return ShareItem{
		ID:         item.ID,
		CalendarID: item.CalendarID,
		UserID:     item.UserID,
		UserName:   item.UserName,
		UserEmail:  item.UserEmail,
		UserAvatar: item.UserAvatar,
		Role:       item.Role,
		CreatedAt:  item.CreatedAt,
		UpdatedAt:  item.UpdatedAt,
	}
}

func sharesFromService(items []calendarservice.ShareItem) []ShareItem {
	out := make([]ShareItem, 0, len(items))
	for _, item := range items {
		out = append(out, shareFromService(item))
	}
	return out
}

func shareCandidateFromService(item calendarservice.ShareCandidate) ShareCandidate {
	return ShareCandidate{
		ID:     item.ID,
		Name:   item.Name,
		Email:  item.Email,
		Avatar: item.Avatar,
	}
}

func shareCandidatesFromService(items []calendarservice.ShareCandidate) []ShareCandidate {
	out := make([]ShareCandidate, 0, len(items))
	for _, item := range items {
		out = append(out, shareCandidateFromService(item))
	}
	return out
}

func reminderFromService(item calendarservice.Reminder) Reminder {
	return Reminder{MinutesBefore: item.MinutesBefore}
}

func remindersFromService(items []calendarservice.Reminder) []Reminder {
	out := make([]Reminder, 0, len(items))
	for _, item := range items {
		out = append(out, reminderFromService(item))
	}
	return out
}

func remindersToService(items *[]Reminder) *[]calendarservice.Reminder {
	if items == nil {
		return nil
	}
	out := make([]calendarservice.Reminder, 0, len(*items))
	for _, item := range *items {
		out = append(out, calendarservice.Reminder{MinutesBefore: item.MinutesBefore})
	}
	return &out
}

func categoriesFromService(items []string) []string {
	out := make([]string, 0, len(items))
	out = append(out, items...)
	return out
}

func eventOccurrenceFromService(item calendarservice.Occurrence) EventOccurrence {
	return EventOccurrence{
		ID:            item.ID,
		CalendarID:    item.CalendarID,
		CalendarName:  item.CalendarName,
		CalendarColor: item.CalendarColor,
		Title:         item.Title,
		Description:   item.Description,
		Location:      item.Location,
		URL:           item.URL,
		Status:        item.Status,
		Transparency:  item.Transparency,
		Categories:    categoriesFromService(item.Categories),
		Reminders:     remindersFromService(item.Reminders),
		Start:         item.Start,
		End:           item.End,
		AllDay:        item.AllDay,
		Timezone:      item.Timezone,
		Recurring:     item.Recurring,
		RecurrenceID:  item.RecurrenceID,
		Editable:      item.Editable,
	}
}

func eventOccurrencesFromService(items []calendarservice.Occurrence) []EventOccurrence {
	out := make([]EventOccurrence, 0, len(items))
	for _, item := range items {
		out = append(out, eventOccurrenceFromService(item))
	}
	return out
}

func eventDetailFromService(item calendarservice.EventDetail) EventDetail {
	return EventDetail{
		ID:           item.ID,
		CalendarID:   item.CalendarID,
		ResourceName: item.ResourceName,
		UID:          item.UID,
		ETag:         item.ETag,
		Title:        item.Title,
		Description:  item.Description,
		Location:     item.Location,
		URL:          item.URL,
		Status:       item.Status,
		Transparency: item.Transparency,
		Visibility:   item.Visibility,
		Categories:   categoriesFromService(item.Categories),
		Reminders:    remindersFromService(item.Reminders),
		Start:        item.Start,
		End:          item.End,
		StartLocal:   item.StartLocal,
		EndLocal:     item.EndLocal,
		Timezone:     item.Timezone,
		AllDay:       item.AllDay,
		Recurring:    item.Recurring,
		RRule:        item.RRule,
		UpdatedAt:    item.UpdatedAt,
	}
}

func importResultFromService(result calendarservice.ImportResult) ImportResult {
	return ImportResult{
		Imported: result.Imported,
		Skipped:  result.Skipped,
		Errors:   categoriesFromService(result.Errors),
	}
}
