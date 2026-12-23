package api

import (
	"context"

	"github.com/gofiber/fiber/v3"
)

// @title           Folio API
// @version         1.0.0
// @description     An API for the Folio app
// @termsOfService  http://swagger.io/terms/

// @contact.name   API Support
// @contact.url    https://github.com/FlameInTheDark
// @contact.email  viktorfreedom@gmail.com

// @license.name  Apache 2.0
// @license.url   http://www.apache.org/licenses/LICENSE-2.0.html

// @host      localhost:3000
// @BasePath  /api/v1

// @securityDefinitions.apikey ApiKeyAuth
// @in header
// @name Authorization

type Server struct {
	fiber *fiber.App
	api   fiber.Router
}

func NewServer() *Server {
	app := fiber.New(fiber.Config{
		StreamRequestBody: true,
		BodyLimit:         10 << 30,
	})
	return &Server{
		fiber: app,
		api:   app.Group("/api/v1"),
	}
}

func (s *Server) Start(address string) error {
	return s.fiber.Listen(address)
}

func (s *Server) StopWithContext(ctx context.Context) error {
	return s.fiber.ShutdownWithContext(ctx)
}
