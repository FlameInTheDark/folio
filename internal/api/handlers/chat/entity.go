package chat

import (
	chatservice "github.com/FlameInTheDark/folio/internal/chat"
	"github.com/gofiber/fiber/v3"
)

type Entity struct {
	service *chatservice.Service
}

func New(service *chatservice.Service) *Entity {
	return &Entity{service: service}
}

func (e *Entity) Name() string {
	return "chat"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/status", e.Status)
	r.Get("/conversations", e.ListConversations)
	r.Get("/conversations/:id<int>", e.GetConversation)
	r.Patch("/conversations/:id<int>", e.RenameConversation)
	r.Delete("/conversations/:id<int>", e.DeleteConversation)
	r.Delete("/conversations", e.DeleteAllConversations)
	r.Post("/messages", e.StreamMessage)
	r.Post("/searches", e.SearchFiles)
	r.Post("/confirmations/:id", e.ResolveConfirmation)
}
