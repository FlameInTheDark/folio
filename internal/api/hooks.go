package api

import "github.com/FlameInTheDark/folio/internal/api/auth"

func (s *Server) RegisterAuthHook(kratos *auth.Kratos) {
	s.fiber.Post("/internal/kratos/after-registration", kratos.AfterRegistration)
}
