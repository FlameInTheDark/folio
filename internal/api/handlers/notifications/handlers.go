package notifications

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	notificationservice "github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/gofiber/fiber/v3"
)

const (
	ErrBadRequest           = "bad request"
	ErrNotificationNotFound = "notification not found"
	ErrUnableToList         = "unable to list notifications"
	ErrUnableToUpdate       = "unable to update notifications"
	ErrUnableToDelete       = "unable to delete notifications"
)

// List returns stored notifications for the current user.
// @ID listNotifications
// @Summary      List notifications
// @Description  Returns stored notifications newest first, with the unread count.
// @Tags         notifications
// @Produce      json
// @Param        limit   query     int     false  "Maximum number of items (default 100, max 200)"
// @Param        before  query     string  false  "Only return notifications older than this notification id"
// @Success      200     {object}  ResponseNotifications
// @Failure      400     {object}  api.ApiErrorResponse
// @Failure      401     {object}  api.ApiErrorResponse
// @Failure      500     {object}  api.ApiErrorResponse
// @Router       /notifications [get]
func (e *Entity) List(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	limit := int32(100)
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 200 {
			limit = int32(parsed)
		}
	}
	var before int64
	if raw := strings.TrimSpace(c.Query("before")); raw != "" {
		parsed, err := itemID(raw)
		if err != nil {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		before = parsed
	}
	items, err := e.svc.List(c.Context(), uid, before, limit)
	if err != nil {
		slog.Error("unable to list notifications", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToList)
	}
	unread, err := e.svc.UnreadCount(c.Context(), uid)
	if err != nil {
		slog.Error("unable to count unread notifications", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToList)
	}
	out := ResponseNotifications{
		Items:       make([]Notification, 0, len(items)),
		UnreadCount: unread,
	}
	for _, item := range items {
		out.Items = append(out.Items, fromService(item))
	}
	if len(items) > 0 && len(items) == int(limit) {
		out.NextCursor = strconv.FormatInt(items[len(items)-1].ID, 10)
	}
	return c.JSON(out)
}

// Stream streams notification changes with SSE.
// @ID streamNotifications
// @Summary      Stream notification changes
// @Description  Streams notification events as Server-Sent Events: notification, notification_read, notification_deleted, notifications_read, notifications_cleared, ready.
// @Tags         notifications
// @Produce      text/event-stream
// @Success      200     {string}  string  "SSE stream"
// @Failure      401     {object}  api.ApiErrorResponse
// @Router       /notifications/stream [get]
func (e *Entity) Stream(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	c.Set(fiber.HeaderContentType, "text/event-stream; charset=utf-8")
	c.Set(fiber.HeaderCacheControl, "no-cache, no-transform")
	c.Set("X-Accel-Buffering", "no")
	c.Status(fiber.StatusOK)

	return c.SendStreamWriter(func(w *bufio.Writer) {
		events, unsubscribe := e.svc.Hub().Subscribe(uid)
		defer unsubscribe()
		write := func(payload string) bool {
			if _, err := w.WriteString(payload); err != nil {
				return false
			}
			if err := w.Flush(); err != nil {
				return false
			}
			return true
		}
		unread, _ := e.svc.UnreadCount(context.Background(), uid)
		ready, _ := e.svc.SSE(notificationservice.Event{
			Name: "ready",
			Data: map[string]any{"unread_count": unread},
		})
		if !write(ready) {
			return
		}
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case event, ok := <-events:
				if !ok {
					return
				}
				payload, err := e.svc.SSE(event)
				if err != nil {
					continue
				}
				if !write(payload) {
					return
				}
			case <-ticker.C:
				if !write(": ping\n\n") {
					return
				}
			}
		}
	})
}

// MarkRead marks one notification as read.
// @ID markNotificationRead
// @Summary      Mark a notification as read
// @Tags         notifications
// @Produce      json
// @Param        id   path      string  true  "Notification id"
// @Success      200  {object}  Notification
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /notifications/{id}/read [patch]
func (e *Entity) MarkRead(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := itemID(c.Params("id"))
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	item, err := e.svc.MarkRead(c.Context(), uid, id)
	if err != nil {
		if errors.Is(err, notificationservice.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrNotificationNotFound)
		}
		slog.Error("unable to mark notification read", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdate)
	}
	return c.JSON(fromService(*item))
}

// MarkAllRead marks every notification as read.
// @ID markAllNotificationsRead
// @Summary      Mark all notifications as read
// @Tags         notifications
// @Produce      json
// @Success      200  {object}  ResponseMarkAllRead
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /notifications/read-all [post]
func (e *Entity) MarkAllRead(c fiber.Ctx) error {
	updated, err := e.svc.MarkAllRead(c.Context(), auth.UserIDFrom(c))
	if err != nil {
		slog.Error("unable to mark all notifications read", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdate)
	}
	return c.JSON(ResponseMarkAllRead{Updated: updated})
}

// Delete removes one notification.
// @ID deleteNotification
// @Summary      Delete a notification
// @Tags         notifications
// @Param        id   path      string  true  "Notification id"
// @Success      204  "Notification deleted"
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /notifications/{id} [delete]
func (e *Entity) Delete(c fiber.Ctx) error {
	id, err := itemID(c.Params("id"))
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if err := e.svc.Delete(c.Context(), auth.UserIDFrom(c), id); err != nil {
		if errors.Is(err, notificationservice.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrNotificationNotFound)
		}
		slog.Error("unable to delete notification", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToDelete)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// Clear removes all notifications for the current user.
// @ID clearNotifications
// @Summary      Clear all notifications
// @Tags         notifications
// @Success      204  "Notifications cleared"
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /notifications [delete]
func (e *Entity) Clear(c fiber.Ctx) error {
	if _, err := e.svc.Clear(c.Context(), auth.UserIDFrom(c)); err != nil {
		slog.Error("unable to clear notifications", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToDelete)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
