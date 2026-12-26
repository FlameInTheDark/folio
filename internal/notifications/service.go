package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/FlameInTheDark/folio/internal/cache"
	notifdb "github.com/FlameInTheDark/folio/internal/database/notifications"
	dbsettings "github.com/FlameInTheDark/folio/internal/database/settings"
	"github.com/FlameInTheDark/folio/internal/userprefs"
)

var ErrNotFound = errors.New("notification not found")

type Notification struct {
	ID        int64          `json:"id,string" swaggertype:"string" example:"2136056033020219392"`
	Type      string         `json:"type" example:"file_uploaded"`
	Title     string         `json:"title" example:"Uploaded report.pdf"`
	Body      string         `json:"body" example:"My files / Work"`
	Data      map[string]any `json:"data"`
	CreatedAt time.Time      `json:"created_at"`
	ReadAt    *time.Time     `json:"read_at,omitempty"`
}

type Input struct {
	UserID   int64
	Type     string
	Category string
	Title    string
	Body     string
	Data     map[string]any
	Dedupe   string
}

type Service struct {
	pool     *pgxpool.Pool
	q        *notifdb.Queries
	settings *dbsettings.Queries
	prefs    *userprefs.Store
	id       *snowflake.Node
	hub      *Hub
}

func NewService(pool *pgxpool.Pool, id *snowflake.Node) *Service {
	settings := dbsettings.New(pool)
	return &Service{
		pool:     pool,
		q:        notifdb.New(pool),
		settings: settings,
		prefs:    userprefs.NewStore(settings, nil),
		id:       id,
		hub:      NewHub(),
	}
}

func (s *Service) SetCache(c *cache.Cache) {
	if s != nil && s.prefs != nil {
		s.prefs.SetCache(c)
	}
}

func (s *Service) Hub() *Hub {
	if s == nil {
		return nil
	}
	return s.hub
}

func (s *Service) Queries() *notifdb.Queries {
	if s == nil {
		return nil
	}
	return s.q
}

func (s *Service) UserPreferences(ctx context.Context, userID int64) userprefs.Settings {
	if s == nil {
		return userprefs.Defaults()
	}
	if s.prefs != nil {
		return s.prefs.Parsed(ctx, userID)
	}
	row, err := s.settings.GetUserSettings(ctx, userID)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			slog.Warn("unable to load notification preferences", slog.Int64("user_id", userID), slog.String("error", err.Error()))
		}
		return userprefs.Defaults()
	}
	return userprefs.Parse(row.Settings)
}

func (s *Service) Create(ctx context.Context, input Input) (*Notification, bool, error) {
	if s == nil || input.UserID == 0 {
		return nil, false, nil
	}
	if input.Category != "" && !s.UserPreferences(ctx, input.UserID).Allowed(input.Category) {
		return nil, false, nil
	}
	data, err := json.Marshal(input.Data)
	if err != nil {
		return nil, false, err
	}
	if len(input.Data) == 0 {
		data = []byte("{}")
	}
	var dedupe *string
	if input.Dedupe != "" {
		value := input.Dedupe
		dedupe = &value
	}
	row, err := s.q.CreateNotification(ctx, notifdb.CreateNotificationParams{
		ID:        s.id.Generate().Int64(),
		UserID:    input.UserID,
		Type:      input.Type,
		Title:     input.Title,
		Body:      input.Body,
		Data:      data,
		DedupeKey: dedupe,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	item := fromDB(row)
	s.hub.Publish(input.UserID, Event{Name: "notification", Data: item})
	return &item, true, nil
}

func (s *Service) List(ctx context.Context, userID, beforeID int64, pageSize int32) ([]Notification, error) {
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 100
	}
	rows, err := s.q.ListNotifications(ctx, notifdb.ListNotificationsParams{
		UserID:   userID,
		BeforeID: beforeID,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, err
	}
	items := make([]Notification, 0, len(rows))
	for _, row := range rows {
		items = append(items, fromDB(row))
	}
	return items, nil
}

func (s *Service) UnreadCount(ctx context.Context, userID int64) (int64, error) {
	return s.q.CountUnreadNotifications(ctx, userID)
}

func (s *Service) MarkRead(ctx context.Context, userID, id int64) (*Notification, error) {
	row, err := s.q.MarkNotificationRead(ctx, notifdb.MarkNotificationReadParams{ID: id, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	item := fromDB(row)
	s.hub.Publish(userID, Event{Name: "notification_read", Data: map[string]any{
		"id":      strconv.FormatInt(item.ID, 10),
		"read_at": item.ReadAt,
	}})
	return &item, nil
}

func (s *Service) MarkAllRead(ctx context.Context, userID int64) (int64, error) {
	count, err := s.q.MarkAllNotificationsRead(ctx, userID)
	if err != nil {
		return 0, err
	}
	s.hub.Publish(userID, Event{Name: "notifications_read", Data: map[string]any{"all": true}})
	return count, nil
}

func (s *Service) Delete(ctx context.Context, userID, id int64) error {
	count, err := s.q.DeleteNotification(ctx, notifdb.DeleteNotificationParams{ID: id, UserID: userID})
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrNotFound
	}
	s.hub.Publish(userID, Event{Name: "notification_deleted", Data: map[string]any{
		"id": strconv.FormatInt(id, 10),
	}})
	return nil
}

func (s *Service) Clear(ctx context.Context, userID int64) (int64, error) {
	count, err := s.q.ClearNotifications(ctx, userID)
	if err != nil {
		return 0, err
	}
	s.hub.Publish(userID, Event{Name: "notifications_cleared", Data: map[string]any{"all": true}})
	return count, nil
}

func (s *Service) PruneBefore(ctx context.Context, before time.Time) (int64, error) {
	return s.q.DeleteExpiredNotifications(ctx, pgtype.Timestamptz{Time: before, Valid: true})
}

func (s *Service) SSE(event Event) (string, error) {
	var payload []byte
	var err error
	if event.Data != nil {
		payload, err = json.Marshal(event.Data)
		if err != nil {
			return "", err
		}
	} else {
		payload = []byte("{}")
	}
	var buffer bytes.Buffer
	buffer.WriteString("event: ")
	buffer.WriteString(event.Name)
	buffer.WriteString("\ndata: ")
	buffer.Write(payload)
	buffer.WriteString("\n\n")
	return buffer.String(), nil
}

func fromDB(row notifdb.Notification) Notification {
	var data map[string]any
	if len(row.Data) > 0 {
		_ = json.Unmarshal(row.Data, &data)
	}
	if data == nil {
		data = map[string]any{}
	}
	item := Notification{
		ID:        row.ID,
		Type:      row.Type,
		Title:     row.Title,
		Body:      row.Body,
		Data:      data,
		CreatedAt: row.CreatedAt.Time,
	}
	if row.ReadAt.Valid {
		value := row.ReadAt.Time
		item.ReadAt = &value
	}
	return item
}

func TargetData(kind string, id int64, extra map[string]any) map[string]any {
	data := map[string]any{
		"target": map[string]any{
			"kind": kind,
			"id":   fmt.Sprintf("%d", id),
		},
	}
	for key, value := range extra {
		data[key] = value
	}
	return data
}
