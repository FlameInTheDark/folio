package api

import "github.com/gofiber/fiber/v3"

type Handler interface {
	Name() string
	Register(r fiber.Router)
}
