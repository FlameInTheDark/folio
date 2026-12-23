package api

import "github.com/gofiber/fiber/v3"

func (s *Server) RegisterMiddlewares(middlewares ...fiber.Handler) {
	for _, m := range middlewares {
		s.api.Use(m)
	}
}
