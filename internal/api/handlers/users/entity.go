package users

import (
	"github.com/FlameInTheDark/filo/internal/database/settings"
	"github.com/FlameInTheDark/filo/internal/database/users"
	"github.com/gofiber/fiber/v3"
)

type Entity struct {
	users    users.Querier
	settings settings.Querier
}

func New(users users.Querier, settings settings.Querier) *Entity {
	return &Entity{
		users:    users,
		settings: settings,
	}
}

func (e *Entity) Name() string {
	return "users"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/me", e.GetMe)
	r.Get("/:id<int>", e.GetUserById)
	r.Patch("/me", e.UpdateUserProfile)

	r.Put("/me/avatar", e.UploadAvatar)
	r.Delete("/me/avatar", e.RemoveAvatar)

	r.Get("/me/settings", e.GetSettings)
	r.Patch("/me/settings", e.SetSettings)
}
