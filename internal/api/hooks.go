package api

import "github.com/FlameInTheDark/filo/internal/api/auth"

func (s *Server) RegisterAuthHook(kratos *auth.Kratos) {
	s.fiber.Post("/internal/kratos/after-registration", kratos.AfterRegistration)
}
