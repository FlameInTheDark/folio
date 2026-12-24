package chat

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
	chatservice "github.com/FlameInTheDark/folio/internal/chat"
	"github.com/gofiber/fiber/v3"
)

// Status returns chat availability and configuration
// @ID getChatStatus
// @Summary      Get chat status
// @Description  Reports whether the configured chat model is available and which capabilities are enabled.
// @Tags         chat
// @Produce      json
// @Success      200  {object}  ResponseChatStatus
// @Failure      401  {object}  api.ApiErrorResponse
// @Router       /chat/status [get]
func (e *Entity) Status(c fiber.Ctx) error {
	return c.JSON(ResponseChatStatus{
		Available:               e.service.Available(),
		Model:                   e.service.Model(),
		ToolsEnabled:            e.service.ToolsEnabled(),
		SemanticSearchAvailable: e.service.SemanticSearchAvailable(),
		Reason:                  e.service.UnavailableReason(),
	})
}

// ListConversations lists chat and search conversations
// @ID listChatConversations
// @Summary      List AI conversations
// @Description  Returns the current user's conversations ordered by most recently updated, including both Files searches and Chat turns.
// @Tags         chat
// @Produce      json
// @Param        limit query int false "Maximum number of conversations" minimum(1) maximum(100) default(50)
// @Param        mode  query string false "Filter by conversation mode" Enums(files,chat)
// @Success      200  {object}  ResponseConversations
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /chat/conversations [get]
func (e *Entity) ListConversations(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	limit := 50
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		limit = n
	}
	mode := strings.ToLower(strings.TrimSpace(c.Query("mode")))
	if mode != "" && mode != "files" && mode != "chat" {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	items, err := e.service.ListConversations(c.Context(), uid, limit, mode)
	if err != nil {
		slog.Error("unable to list conversations", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToList)
	}
	out := make([]ChatConversation, 0, len(items))
	for _, item := range items {
		out = append(out, conversationFromService(item))
	}
	return c.JSON(ResponseConversations{Items: out})
}

// GetConversation returns one conversation with its turns
// @ID getChatConversation
// @Summary      Get AI conversation
// @Description  Returns a conversation and all its turns, including search results, citations, and tool traces.
// @Tags         chat
// @Produce      json
// @Param        id path string true "Conversation ID"
// @Success      200  {object}  ChatConversationDetail
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /chat/conversations/{id} [get]
func (e *Entity) GetConversation(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := conversationIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	detail, err := e.service.GetConversation(c.Context(), uid, id)
	if err != nil {
		if errors.Is(err, chatservice.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrConversationNotFound)
		}
		slog.Error("unable to get conversation", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetConversation)
	}
	return c.JSON(conversationDetailFromService(detail))
}

// RenameConversation renames a conversation
// @ID renameChatConversation
// @Summary      Rename AI conversation
// @Description  Updates the title of a conversation owned by the current user.
// @Tags         chat
// @Accept       json
// @Produce      json
// @Param        id      path string               true "Conversation ID"
// @Param        request body RequestRename        true "New title"
// @Success      200     {object} ChatConversation
// @Failure      400     {object} api.ApiErrorResponse
// @Failure      401     {object} api.ApiErrorResponse
// @Failure      404     {object} api.ApiErrorResponse
// @Failure      500     {object} api.ApiErrorResponse
// @Router       /chat/conversations/{id} [patch]
func (e *Entity) RenameConversation(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := conversationIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	param := new(RequestRename)
	if err := c.Bind().Body(param); err != nil || strings.TrimSpace(param.Title) == "" {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	conv, err := e.service.RenameConversation(c.Context(), uid, id, param.Title)
	if err != nil {
		if errors.Is(err, chatservice.ErrBadRequest) {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		if errors.Is(err, chatservice.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrConversationNotFound)
		}
		slog.Error("unable to rename conversation", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRename)
	}
	return c.JSON(conversationFromService(conv))
}

// DeleteConversation deletes one conversation
// @ID deleteChatConversation
// @Summary      Delete AI conversation
// @Description  Deletes a conversation and all of its turns.
// @Tags         chat
// @Param        id path string true "Conversation ID"
// @Success      204
// @Failure      400  {object}  api.ApiErrorResponse
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      404  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /chat/conversations/{id} [delete]
func (e *Entity) DeleteConversation(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := conversationIDParam(c)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	if err := e.service.DeleteConversation(c.Context(), uid, id); err != nil {
		if errors.Is(err, chatservice.ErrNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrConversationNotFound)
		}
		slog.Error("unable to delete conversation", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToDelete)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// DeleteAllConversations deletes all conversations for the current user
// @ID deleteAllChatConversations
// @Summary      Clear AI history
// @Description  Deletes all conversations and turns for the current user.
// @Tags         chat
// @Success      204
// @Failure      401  {object}  api.ApiErrorResponse
// @Failure      500  {object}  api.ApiErrorResponse
// @Router       /chat/conversations [delete]
func (e *Entity) DeleteAllConversations(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	if err := e.service.DeleteAllConversations(c.Context(), uid); err != nil {
		slog.Error("unable to clear conversations", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToDelete)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// SearchFiles runs a semantic file search and records it as a Files turn
// @ID searchChatFiles
// @Summary      Search files and record history
// @Description  Runs the same semantic search as /search/ai and stores the turn in conversation history when history saving is enabled. Accepts multipart/form-data with an optional reference file part for search-by-reference; question is optional when a reference file is attached. JSON with the same fields or a legacy scope object is also accepted.
// @Tags         chat
// @Param        request body RequestSearch true "Files search request"
// @Accept       multipart/form-data
// @Produce      json
// @Success      200     {object} ChatTurn
// @Failure      400     {object} api.ApiErrorResponse
// @Failure      401     {object} api.ApiErrorResponse
// @Failure      403     {object} api.ApiErrorResponse
// @Failure      404     {object} api.ApiErrorResponse
// @Failure      409     {object} api.ApiErrorResponse
// @Failure      500     {object} api.ApiErrorResponse
// @Router       /chat/searches [post]
func (e *Entity) SearchFiles(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	input, err := parseSearchInput(c)
	if err != nil {
		if errors.Is(err, errReferenceTooLarge) {
			return api.Error(c, fiber.StatusBadRequest, ErrReferenceTooLarge)
		}
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	turn, err := e.service.SearchTurn(c.Context(), uid, input)
	if err != nil {
		return e.respondError(c, err)
	}
	return c.JSON(turnFromService(turn))
}

// StreamMessage streams a chat response using Server-Sent Events
// @ID streamChatMessage
// @Summary      Stream a chat response
// @Description  Starts or continues a chat conversation and streams events as text/event-stream: meta, status, tool_call, tool_result, token, done, error. If conversation_id is omitted, a new conversation is created when history saving is enabled. When history saving is disabled, pass recent turns in history for multi-turn context and nothing is persisted.
// @Tags         chat
// @Accept       json
// @Produce      text/event-stream
// @Param        request body RequestMessage true "Chat message request"
// @Success      200     {string} string "SSE stream"
// @Failure      400     {object} api.ApiErrorResponse
// @Failure      401     {object} api.ApiErrorResponse
// @Failure      403     {object} api.ApiErrorResponse
// @Failure      404     {object} api.ApiErrorResponse
// @Failure      409     {object} api.ApiErrorResponse
// @Failure      500     {object} api.ApiErrorResponse
// @Failure      503     {object} api.ApiErrorResponse
// @Router       /chat/messages [post]
func (e *Entity) StreamMessage(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	param := new(RequestMessage)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	conversationID, err := parseOptionalID(param.ConversationID)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	folderID, fileID, err := parseRequestScope(param.Scope)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	history := make([]chatservice.HistoryTurn, 0, len(param.History))
	for _, turn := range param.History {
		history = append(history, chatservice.HistoryTurn{
			Mode:      turn.Mode,
			Question:  turn.Question,
			Answer:    turn.Answer,
			Results:   fileSnapshotsToService(turn.Results),
			Citations: fileSnapshotsToService(turn.Citations),
			ToolCalls: toolTracesToService(turn.ToolCalls),
		})
	}
	run, err := e.service.PrepareChat(c.Context(), uid, chatservice.ChatInput{
		ConversationID: conversationID,
		Question:       param.Question,
		FolderID:       folderID,
		FileID:         fileID,
		Timezone:       param.Timezone,
		History:        history,
	})
	if err != nil {
		return e.respondError(c, err)
	}

	c.Set(fiber.HeaderContentType, "text/event-stream; charset=utf-8")
	c.Set(fiber.HeaderCacheControl, "no-cache, no-transform")
	c.Set("X-Accel-Buffering", "no")
	c.Status(fiber.StatusOK)

	return c.SendStreamWriter(func(w *bufio.Writer) {
		runCtx, cancel := context.WithTimeout(context.Background(), run.Timeout())
		defer cancel()
		events := make(chan chatservice.Event, 64)
		done := make(chan error, 1)
		go func() {
			defer close(events)
			done <- run.Execute(runCtx, func(event chatservice.Event) error {
				select {
				case events <- event:
					return nil
				case <-runCtx.Done():
					return runCtx.Err()
				}
			})
		}()

		write := func(payload string) bool {
			if _, err := w.WriteString(payload); err != nil {
				return false
			}
			if err := w.Flush(); err != nil {
				return false
			}
			return true
		}

		// Writing is the only way to notice that the client is gone, so ping often
		// enough that a stopped answer does not keep the conversation busy.
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case event, ok := <-events:
				if !ok {
					select {
					case err := <-done:
						if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
							slog.Warn("chat stream ended with error", slog.Int64("user_id", uid), slog.String("error", err.Error()))
						}
					default:
					}
					return
				}
				payload, err := event.SSE()
				if err != nil {
					slog.Error("unable to encode chat event", slog.String("event", event.Name), slog.String("error", err.Error()))
					cancel()
					return
				}
				if !write(payload) {
					cancel()
					return
				}
			case <-ticker.C:
				if !write(": ping\n\n") {
					cancel()
					return
				}
			}
		}
	})
}

// ResolveConfirmation confirms or cancels a pending chat action
// @ID resolveChatConfirmation
// @Summary      Confirm or cancel a pending action
// @Description  Executes or cancels an action that a chat tool prepared for UI confirmation, such as deleting a calendar event.
// @Tags         chat
// @Accept       json
// @Produce      json
// @Param        id      path string              true "Confirmation ID"
// @Param        request body RequestConfirmation true "Confirmation decision"
// @Success      200     {object} ResponseConfirmation
// @Failure      400     {object} api.ApiErrorResponse
// @Failure      401     {object} api.ApiErrorResponse
// @Failure      404     {object} api.ApiErrorResponse
// @Failure      500     {object} api.ApiErrorResponse
// @Router       /chat/confirmations/{id} [post]
func (e *Entity) ResolveConfirmation(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id := strings.TrimSpace(c.Params("id"))
	param := new(RequestConfirmation)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	action := strings.ToLower(strings.TrimSpace(param.Action))
	if id == "" || (action != "confirm" && action != "cancel") {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	outcome, err := e.service.ResolveConfirmation(c.Context(), uid, id, action)
	if err != nil {
		if errors.Is(err, chatservice.ErrBadRequest) {
			return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
		}
		if errors.Is(err, chatservice.ErrConfirmationNotFound) {
			return api.Error(c, fiber.StatusNotFound, ErrConfirmationNotFound)
		}
		slog.Error("unable to resolve chat confirmation", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrInternal)
	}
	return c.JSON(confirmationFromService(outcome))
}

func (e *Entity) respondError(c fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, chatservice.ErrBadRequest), errors.Is(err, chatservice.ErrModeMismatch):
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	case errors.Is(err, chatservice.ErrNotFound):
		return api.Error(c, fiber.StatusNotFound, ErrConversationNotFound)
	case errors.Is(err, chatservice.ErrBusy):
		return api.Error(c, fiber.StatusConflict, ErrConversationBusy)
	case errors.Is(err, chatservice.ErrUnavailable):
		return api.Error(c, fiber.StatusServiceUnavailable, ErrChatUnavailable)
	case errors.Is(err, chatservice.ErrScopeDenied):
		return api.Error(c, fiber.StatusForbidden, ErrScopeNotAllowed)
	case errors.Is(err, chatservice.ErrSearchUnavailable):
		return api.Error(c, fiber.StatusServiceUnavailable, ErrAISearchUnavailable)
	case errors.Is(err, chatservice.ErrReferenceUnsupported):
		return api.Error(c, fiber.StatusBadRequest, ErrReferenceUnsupported)
	case errors.Is(err, chatservice.ErrReferenceEmpty):
		return api.Error(c, fiber.StatusBadRequest, ErrReferenceEmpty)
	case errors.Is(err, chatservice.ErrReferenceInvalid):
		return api.Error(c, fiber.StatusBadRequest, ErrReferenceInvalid)
	case errors.Is(err, chatservice.ErrReferenceEmbedding):
		return api.Error(c, fiber.StatusServiceUnavailable, ErrReferenceEmbedding)
	case errors.Is(err, chatservice.ErrUnableToSearch):
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToSearch)
	default:
		slog.Error("chat request failed", slog.String("error", err.Error()))
		return api.Error(c, fiber.StatusInternalServerError, ErrInternal)
	}
}

func conversationIDParam(c fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(c.Params("id")), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func parseOptionalID(raw string) (*int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return nil, errors.New("invalid id")
	}
	return &id, nil
}

func parseRequestScope(scope *RequestScope) (*int64, *int64, error) {
	if scope == nil {
		return nil, nil, nil
	}
	folderID, err := parseOptionalID(scope.FolderID)
	if err != nil {
		return nil, nil, err
	}
	fileID, err := parseOptionalID(scope.FileID)
	if err != nil {
		return nil, nil, err
	}
	if folderID != nil && fileID != nil {
		return nil, nil, errors.New("scope can only contain folder_id or file_id")
	}
	return folderID, fileID, nil
}
