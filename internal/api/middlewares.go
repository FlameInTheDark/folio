package api

import "github.com/gofiber/fiber/v3"

func (s *Server) RegisterMiddlewares(middlewares ...fiber.Handler) {
	s.fiber.Use(middlewares)
}
