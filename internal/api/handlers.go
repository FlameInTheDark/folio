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
