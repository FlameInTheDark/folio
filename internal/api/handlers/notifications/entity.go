package notifications

import (
	notificationservice "github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/gofiber/fiber/v3"
)

type Entity struct {
	svc *notificationservice.Service
}

func New(svc *notificationservice.Service) *Entity {
	return &Entity{svc: svc}
}

func (e *Entity) Name() string {
	return "notifications"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("", e.List)
	r.Get("/stream", e.Stream)
	r.Post("/read-all", e.MarkAllRead)
	r.Patch("/:id<int>/read", e.MarkRead)
	r.Delete("/:id<int>", e.Delete)
	r.Delete("", e.Clear)
}
