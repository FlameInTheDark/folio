package users

import (
	"github.com/FlameInTheDark/filo/internal/database/users"
	"github.com/gofiber/fiber/v3"
)

type Entity struct {
	users users.Querier
}

func New(users users.Querier) *Entity {
	return &Entity{
		users: users,
	}
}

func (e *Entity) Name() string {
	return "users"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/me", e.GetMe)
	r.Get("/:id<int>", e.GetUserById)
	r.Post("/me", e.UpdateUserProfile)
	r.Delete("/me/avatar", e.RemoveAvatar)
}
