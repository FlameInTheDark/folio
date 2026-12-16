package api

import (
	"context"

	"github.com/gofiber/fiber/v3"
)

type Server struct {
	fiber *fiber.App
	api fiber.Router
}

func NewServer() *Server {
	app := fiber.New()
	return &Server{
		fiber: app,
		api: app.Group("/api/v1"),
	}
}

func (s *Server) Start(address string) error {
	return s.fiber.Listen(address)
}

func (s *Server) StopWithContext(ctx context.Context) error {
	return s.fiber.ShutdownWithContext(ctx)
}
