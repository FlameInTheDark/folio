package api

// RegisterHandlers registers all provided handlers under /api route
func (s *Server) RegisterHandlers(handlers ...Handler) {
	for _, h := range handlers {
		if h.Name() == "" {
			h.Register(s.api)
			continue
		}
		g := s.api.Group(h.Name())
		h.Register(g)
	}
}

// RegisterRootHandlers registers handlers directly on the root fiber app.
func (s *Server) RegisterRootHandlers(handlers ...Handler) {
	for _, h := range handlers {
		h.Register(s.fiber.Group(""))
	}
}
