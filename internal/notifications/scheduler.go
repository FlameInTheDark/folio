package notifications

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	calendarservice "github.com/FlameInTheDark/folio/internal/calendar"
)

const (
	defaultSchedulerInterval = 20 * time.Second
	defaultReminderGrace     = 10 * time.Minute
	defaultReminderLookahead = 8 * 24 * time.Hour
)

type Scheduler struct {
	svc       *Service
	calendar  *calendarservice.Service
	interval  time.Duration
	grace     time.Duration
	lookahead time.Duration
}

func NewScheduler(svc *Service, calendar *calendarservice.Service) *Scheduler {
	return &Scheduler{
		svc:       svc,
		calendar:  calendar,
		interval:  defaultSchedulerInterval,
		grace:     defaultReminderGrace,
		lookahead: defaultReminderLookahead,
	}
}

func (s *Scheduler) Run(ctx context.Context) {
	if s == nil || s.svc == nil || s.calendar == nil {
		return
	}
	slog.Info("notification scheduler started")
	defer slog.Info("notification scheduler stopped")
	s.runOnce(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

func (s *Scheduler) runOnce(ctx context.Context) {
	owners, err := s.svc.q.ListCalendarNotificationOwners(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("unable to list calendar owners for reminders", slog.String("error", err.Error()))
		}
		return
	}
	for _, userID := range owners {
		if ctx.Err() != nil {
			return
		}
		if err := s.dispatchUser(ctx, userID); err != nil {
			slog.Warn("unable to dispatch calendar reminders", slog.Int64("user_id", userID), slog.String("error", err.Error()))
		}
	}
}

func (s *Scheduler) dispatchUser(ctx context.Context, userID int64) error {
	prefs := s.svc.UserPreferences(ctx, userID)
	if !prefs.Allowed("calendar_reminders") {
		return nil
	}
	now := time.Now()
	// Align the query window to a bucket so repeated 20-second scheduler ticks
	// can reuse the same cached occurrence range. Filtering below still uses
	// the real current time.
	const windowBucket = 15 * time.Minute
	rangeStart := now.Add(-48 * time.Hour).UTC().Truncate(windowBucket)
	rangeEnd := now.Add(s.lookahead).UTC().Truncate(windowBucket).Add(windowBucket)
	items, err := s.calendar.ListOccurrences(ctx, userID, nil, rangeStart, rangeEnd)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Status == "CANCELLED" {
			continue
		}
		for _, reminder := range item.Reminders {
			if reminder.MinutesBefore < 0 {
				continue
			}
			trigger, ok := reminderTriggerTime(item, reminder.MinutesBefore, prefs.Calendar.AllDayNotificationTime)
			if !ok || trigger.After(now) || trigger.Before(now.Add(-s.grace)) {
				continue
			}
			if err := s.createReminder(ctx, userID, item, reminder.MinutesBefore, trigger); err != nil {
				slog.Warn("unable to create calendar reminder notification", slog.Int64("user_id", userID), slog.Int64("event_id", item.ID), slog.String("error", err.Error()))
			}
		}
	}
	return nil
}

func (s *Scheduler) createReminder(ctx context.Context, userID int64, item calendarservice.Occurrence, minutes int, trigger time.Time) error {
	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = "Calendar event"
	}
	when := reminderWhenText(item, trigger, minutes)
	body := when
	if strings.TrimSpace(item.CalendarName) != "" {
		body = fmt.Sprintf("%s · %s", body, item.CalendarName)
	}
	dedupe := fmt.Sprintf("calendar_reminder:%d:%s:%d:%d", item.ID, item.Start, minutes, trigger.Unix())
	_, _, err := s.svc.Create(ctx, Input{
		UserID:   userID,
		Type:     "calendar_reminder",
		Category: "calendar_reminders",
		Title:    title,
		Body:     body,
		Dedupe:   dedupe,
		Data: TargetData("calendar_event", item.ID, map[string]any{
			"calendar_id":      fmt.Sprintf("%d", item.CalendarID),
			"occurrence_start": item.Start,
		}),
	})
	return err
}

func reminderTriggerTime(item calendarservice.Occurrence, minutes int, allDayTime string) (time.Time, bool) {
	loc := time.UTC
	if strings.TrimSpace(item.Timezone) != "" {
		if loaded, err := time.LoadLocation(item.Timezone); err == nil {
			loc = loaded
		}
	}
	if item.AllDay {
		day, err := time.ParseInLocation("2006-01-02", item.Start, loc)
		if err != nil {
			return time.Time{}, false
		}
		if minutes%1440 == 0 {
			hour, minute := parseClock(allDayTime)
			trigger := day.AddDate(0, 0, -(minutes / 1440)).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
			return trigger, true
		}
		return day.Add(-time.Duration(minutes) * time.Minute), true
	}
	start, err := time.Parse(time.RFC3339, item.Start)
	if err != nil {
		return time.Time{}, false
	}
	return start.Add(-time.Duration(minutes) * time.Minute), true
}

func parseClock(value string) (int, int) {
	parsed, err := time.Parse("15:04", strings.TrimSpace(value))
	if err != nil {
		return 9, 0
	}
	return parsed.Hour(), parsed.Minute()
}

func reminderWhenText(item calendarservice.Occurrence, trigger time.Time, minutes int) string {
	if item.AllDay {
		if minutes == 0 {
			return "Today"
		}
		if minutes%1440 == 0 {
			days := minutes / 1440
			if days == 1 {
				return "Tomorrow is the day"
			}
			return fmt.Sprintf("In %d days", days)
		}
		return "All-day event"
	}
	loc := time.Local
	if strings.TrimSpace(item.Timezone) != "" {
		if loaded, err := time.LoadLocation(item.Timezone); err == nil {
			loc = loaded
		}
	}
	start, err := time.Parse(time.RFC3339, item.Start)
	if err != nil {
		start = trigger
	}
	if minutes == 0 {
		return fmt.Sprintf("Starts at %s", start.In(loc).Format("15:04"))
	}
	return fmt.Sprintf("Starts %s at %s", start.In(loc).Format("Mon, Jan 2"), start.In(loc).Format("15:04"))
}
