package chat

import (
	"errors"
	"log/slog"

	"github.com/FlameInTheDark/folio/internal/api"
	chatservice "github.com/FlameInTheDark/folio/internal/chat"
	"github.com/gofiber/fiber/v3"
)

const (
	ErrBadRequest              = "bad request"
	ErrConversationNotFound    = "conversation not found"
	ErrConversationBusy        = "a response is already being generated"
	ErrChatUnavailable         = "AI chat is unavailable"
	ErrScopeNotAllowed         = "scope is not accessible"
	ErrUnableToSearch          = "unable to search files"
	ErrAISearchUnavailable     = "AI search is unavailable"
	ErrUnableToRename          = "unable to rename conversation"
	ErrUnableToDelete          = "unable to delete conversation"
	ErrUnableToList            = "unable to list conversations"
	ErrUnableToGetConversation = "unable to get conversation"
	ErrUnableToSave            = "unable to save conversation"
	ErrConfirmationNotFound    = "confirmation not found or expired"
	ErrReferenceTooLarge       = "reference file is too large"
	ErrReferenceUnsupported    = "this file type is not supported for reference search"
	ErrReferenceEmpty          = "this file has no content that can be searched"
	ErrReferenceInvalid        = "could not read the reference file"
	ErrReferenceEmbedding      = "could not generate an embedding for the reference file"
	ErrInternal                = "internal server error"
)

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
