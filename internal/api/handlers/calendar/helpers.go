package calendar

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/gofiber/fiber/v3"
)

func (e *Entity) notifyCalendarChange(ctx context.Context, actorID, calendarID, eventID int64, title, action string) {
	if e.notifications == nil || calendarID == 0 {
		return
	}
	recipients, err := e.svc.NotificationRecipients(ctx, calendarID)
	if err != nil {
		slog.Warn("unable to load calendar recipients", slog.Int64("calendar_id", calendarID), slog.String("error", err.Error()))
		return
	}
	message := title + " was created"
	label := "Created"
	switch action {
	case "updated":
		message = title + " was updated"
		label = "Updated"
	case "deleted":
		message = title + " was deleted"
		label = "Deleted"
	}
	for _, userID := range recipients {
		if userID == actorID {
			continue
		}
		if _, _, err := e.notifications.Create(ctx, notifications.Input{
			UserID:   userID,
			Type:     "calendar_event_" + action,
			Category: "calendar_changes",
			Title:    message,
			Body:     label + " in a shared calendar",
			Data: notifications.TargetData("calendar_event", eventID, map[string]any{
				"calendar_id": strconv.FormatInt(calendarID, 10),
			}),
		}); err != nil {
			slog.Warn("unable to create calendar change notification", slog.Int64("user_id", userID), slog.Int64("event_id", eventID), slog.String("error", err.Error()))
		}
	}
}

func (e *Entity) notifyCalendarShared(ctx context.Context, actorID, calendarID, recipientID int64, calendarName, role string) {
	if e.notifications == nil || recipientID == 0 || recipientID == actorID {
		return
	}
	if calendarName == "" {
		calendarName = "a calendar"
	}
	if _, _, err := e.notifications.Create(ctx, notifications.Input{
		UserID:   recipientID,
		Type:     "calendar_shared",
		Category: "sharing",
		Title:    calendarName + " was shared with you",
		Body:     fmt.Sprintf("You have %s access", role),
		Data: notifications.TargetData("calendar", calendarID, map[string]any{
			"calendar_id": strconv.FormatInt(calendarID, 10),
		}),
	}); err != nil {
		slog.Warn("unable to create calendar share notification", slog.Int64("user_id", recipientID), slog.Int64("calendar_id", calendarID), slog.String("error", err.Error()))
	}
}

func (e *Entity) enabled(ctx context.Context) bool {
	if e.admin == nil {
		return false
	}
	settings, err := e.admin.GetSettings(ctx)
	if err != nil {
		return false
	}
	return settings.Calendar.Enabled
}

func (e *Entity) requireEnabled(c fiber.Ctx) error {
	if !e.enabled(c.Context()) {
		return api.Error(c, fiber.StatusNotFound, ErrCalendarDisabled)
	}
	return nil
}

func calendarIDParam(c fiber.Ctx) (int64, error) {
	id, err := api.PathID(c, "id")
	if err != nil {
		return 0, errors.New(ErrInvalidCalendarID)
	}
	return id, nil
}

func eventIDParam(c fiber.Ctx) (int64, error) {
	id, err := api.PathID(c, "id")
	if err != nil {
		return 0, errors.New(ErrInvalidEventID)
	}
	return id, nil
}

func shareIDParam(c fiber.Ctx) (int64, error) {
	id, err := api.PathID(c, "shareId")
	if err != nil {
		return 0, errors.New(ErrInvalidShareID)
	}
	return id, nil
}

func parseRangeTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New(ErrRangeRequired)
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New(ErrInvalidDateTime)
}

func parseCalendarIDs(raw string) ([]int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var ids []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New(ErrInvalidCalendarID)
		}
		ids = append(ids, id)
	}
	return ids, nil
}
