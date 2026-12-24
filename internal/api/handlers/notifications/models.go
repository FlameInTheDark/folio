package notifications

import (
	"encoding/json"
	"strconv"
	"time"

	notificationservice "github.com/FlameInTheDark/folio/internal/notifications"
)

type NotificationTarget struct {
	Kind string `json:"kind" example:"file"`
	ID   string `json:"id" example:"7284105190000001024"`
}

type NotificationData struct {
	Target          *NotificationTarget `json:"target,omitempty"`
	CalendarID      string              `json:"calendar_id,omitempty"`
	OccurrenceStart string              `json:"occurrence_start,omitempty"`
	Role            string              `json:"role,omitempty"`
}

type Notification struct {
	ID        int64            `json:"id,string" swaggertype:"string" example:"2136056033020219392"`
	Type      string           `json:"type" example:"file_uploaded"`
	Title     string           `json:"title" example:"Uploaded report.pdf"`
	Body      string           `json:"body" example:"My files / Work"`
	Data      NotificationData `json:"data"`
	CreatedAt time.Time        `json:"created_at" swaggertype:"string" format:"date-time"`
	ReadAt    *time.Time       `json:"read_at,omitempty" swaggertype:"string" format:"date-time"`
}

type ResponseNotifications struct {
	Items       []Notification `json:"items"`
	UnreadCount int64          `json:"unread_count"`
	NextCursor  string         `json:"next_cursor,omitempty"`
}

type ResponseMarkAllRead struct {
	Updated int64 `json:"updated"`
}

func fromService(item notificationservice.Notification) Notification {
	var data NotificationData
	if len(item.Data) > 0 {
		if raw, err := json.Marshal(item.Data); err == nil {
			_ = json.Unmarshal(raw, &data)
		}
	}
	return Notification{
		ID:        item.ID,
		Type:      item.Type,
		Title:     item.Title,
		Body:      item.Body,
		Data:      data,
		CreatedAt: item.CreatedAt,
		ReadAt:    item.ReadAt,
	}
}

func itemID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, err
	}
	return id, nil
}
