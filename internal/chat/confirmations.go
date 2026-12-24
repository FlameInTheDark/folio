package chatservice

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	chatdb "github.com/FlameInTheDark/folio/internal/database/chat"
)

const confirmationTTL = 15 * time.Minute

var confirmationFallbackSeq atomic.Int64

type pendingCalendarAction struct {
	Kind         string
	Action       string
	Title        string
	Detail       string
	EventID      int64
	CalendarID   int64
	Scope        string
	RecurrenceID string
}

type pendingConfirmation struct {
	Confirmation   ToolConfirmation
	Action         pendingCalendarAction
	UserID         int64
	ConversationID int64
	TurnID         int64
	Persisted      bool
	SourceKey      string
	CreatedAt      time.Time
}

func (s *Service) nextConfirmationID() string {
	if s != nil && s.id != nil {
		return strconv.FormatInt(s.id.Generate().Int64(), 10)
	}
	return fmt.Sprintf("confirmation-%d-%d", time.Now().UnixNano(), confirmationFallbackSeq.Add(1))
}

func (s *Service) newConfirmation(state *requestState, action pendingCalendarAction) ToolConfirmation {
	now := time.Now()
	confirmation := ToolConfirmation{
		ID:     s.nextConfirmationID(),
		Status: "pending",
		Kind:   action.Kind,
		Action: action.Action,
		Title:  action.Title,
		Detail: action.Detail,
	}
	if state == nil {
		return confirmation
	}
	sourceKey := fmt.Sprintf("%s:%d:%d:%s:%s", action.Kind, action.EventID, action.CalendarID, action.Scope, action.RecurrenceID)
	record := &pendingConfirmation{
		Confirmation:   confirmation,
		Action:         action,
		UserID:         state.userID,
		ConversationID: state.conversationID,
		TurnID:         state.turnID,
		Persisted:      state.persisted,
		SourceKey:      sourceKey,
		CreatedAt:      now,
	}

	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if s.confirmations == nil {
		s.confirmations = map[string]*pendingConfirmation{}
	}
	for id, existing := range s.confirmations {
		if now.Sub(existing.CreatedAt) > confirmationTTL {
			delete(s.confirmations, id)
			continue
		}
		if existing.TurnID == state.turnID && existing.UserID == state.userID && existing.SourceKey == sourceKey {
			return existing.Confirmation
		}
	}
	s.confirmations[confirmation.ID] = record
	return confirmation
}

func confirmationToolResult(confirmation ToolConfirmation) map[string]any {
	return map[string]any{
		"confirmation_required": true,
		"confirmation":          confirmation,
		"instruction":           "The confirmation card with Confirm and Cancel buttons is already shown to the user in the chat UI. Do not ask the user for permission or confirmation in text, and do not call this tool again. Briefly tell the user that the action is waiting for confirmation in the card below.",
	}
}

func (s *Service) ResolveConfirmation(ctx context.Context, uid int64, id, action string) (ConfirmationOutcome, error) {
	id = strings.TrimSpace(id)
	action = strings.ToLower(strings.TrimSpace(action))
	if id == "" || (action != "confirm" && action != "cancel") {
		return ConfirmationOutcome{}, ErrBadRequest
	}

	now := time.Now()
	s.pendingMu.Lock()
	record, ok := s.confirmations[id]
	if ok && record.UserID == uid {
		delete(s.confirmations, id)
	} else {
		ok = false
	}
	s.pendingMu.Unlock()
	if !ok {
		return ConfirmationOutcome{}, ErrConfirmationNotFound
	}

	if now.Sub(record.CreatedAt) > confirmationTTL {
		confirmation := record.Confirmation
		confirmation.Status = "failed"
		confirmation.Message = "This confirmation has expired. Ask Folio AI to try the action again."
		outcome := ConfirmationOutcome{Confirmation: confirmation, Summary: "Confirmation expired", ToolStatus: "error"}
		s.updateTurnConfirmation(ctx, record, confirmation, outcome.Summary, outcome.ToolStatus)
		return outcome, nil
	}

	if action == "cancel" {
		confirmation := record.Confirmation
		confirmation.Status = "cancelled"
		confirmation.Message = "Cancelled. Nothing was deleted."
		outcome := ConfirmationOutcome{Confirmation: confirmation, Summary: "Cancelled", ToolStatus: "ok"}
		s.updateTurnConfirmation(ctx, record, confirmation, outcome.Summary, outcome.ToolStatus)
		return outcome, nil
	}

	confirmation := record.Confirmation
	summary := ""
	var err error
	switch record.Action.Kind {
	case "delete_calendar_event":
		if availErr := s.calendarToolAvailable(ctx); availErr != nil {
			err = availErr
		} else {
			err = s.calendar.DeleteEvent(ctx, uid, record.Action.EventID, record.Action.Scope, record.Action.RecurrenceID)
		}
		summary = "Deleted \"" + truncateRunes(record.Action.Title, 60) + "\""
	case "delete_calendar":
		if availErr := s.calendarToolAvailable(ctx); availErr != nil {
			err = availErr
		} else {
			err = s.calendar.DeleteCalendar(ctx, uid, record.Action.CalendarID)
		}
		summary = "Deleted \"" + truncateRunes(record.Action.Title, 60) + "\""
	default:
		err = fmt.Errorf("unsupported confirmation action")
		summary = "Action failed"
	}
	if err != nil {
		message := "calendar request failed"
		if record.Action.Kind == "delete_calendar_event" || record.Action.Kind == "delete_calendar" {
			if strings.Contains(err.Error(), "calendar is disabled") || strings.Contains(err.Error(), "calendar is not available") {
				message = err.Error()
			} else {
				message = calendarErrorMessage(err)
			}
		}
		confirmation.Status = "failed"
		confirmation.Message = message
		outcome := ConfirmationOutcome{Confirmation: confirmation, Summary: "Delete failed", ToolStatus: "error"}
		s.updateTurnConfirmation(ctx, record, confirmation, outcome.Summary, outcome.ToolStatus)
		return outcome, nil
	}

	confirmation.Status = "confirmed"
	confirmation.Message = summary + "."
	outcome := ConfirmationOutcome{Confirmation: confirmation, Summary: summary, ToolStatus: "ok"}
	s.updateTurnConfirmation(ctx, record, confirmation, outcome.Summary, outcome.ToolStatus)
	return outcome, nil
}

func (s *Service) updateTurnConfirmation(ctx context.Context, record *pendingConfirmation, confirmation ToolConfirmation, summary, toolStatus string) {
	if record == nil || !record.Persisted || record.TurnID == 0 || s.chatQ == nil {
		return
	}
	updateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	row, err := s.chatQ.GetTurn(updateCtx, record.TurnID)
	if err != nil {
		slog.Warn("unable to load chat turn for confirmation update", slog.Int64("turn_id", record.TurnID), slog.String("error", err.Error()))
		return
	}
	if row.ConversationID != record.ConversationID {
		return
	}
	var traces []ToolTrace
	if len(row.ToolCalls) > 0 {
		if err := json.Unmarshal(row.ToolCalls, &traces); err != nil {
			slog.Warn("unable to decode chat tool calls", slog.Int64("turn_id", record.TurnID), slog.String("error", err.Error()))
			return
		}
	}
	found := false
	for i := range traces {
		if traces[i].Confirmation == nil || traces[i].Confirmation.ID != confirmation.ID {
			continue
		}
		c := confirmation
		traces[i].Confirmation = &c
		traces[i].Summary = summary
		traces[i].Status = toolStatus
		if toolStatus == "error" {
			traces[i].Error = confirmation.Message
		} else {
			traces[i].Error = ""
		}
		found = true
		break
	}
	if !found {
		return
	}
	raw, err := json.Marshal(traces)
	if err != nil {
		return
	}
	if _, err := s.chatQ.UpdateTurnToolCalls(updateCtx, chatdb.UpdateTurnToolCallsParams{
		ToolCalls: raw,
		ID:        record.TurnID,
	}); err != nil {
		slog.Warn("unable to persist chat confirmation state", slog.Int64("turn_id", record.TurnID), slog.String("error", err.Error()))
	}
}
