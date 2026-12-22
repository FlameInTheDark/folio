package search

import (
	"github.com/FlameInTheDark/filo/internal/database/nodes"
	"github.com/FlameInTheDark/filo/internal/filesearch"
	searchengine "github.com/FlameInTheDark/filo/internal/search"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	search   searchengine.Engine
	nodes    *nodes.Queries
	aiSearch *filesearch.Service
}

func New(
	pool *pgxpool.Pool,
	engine searchengine.Engine,
	aiSearch *filesearch.Service,
) *Entity {
	return &Entity{
		search:   engine,
		nodes:    nodes.New(pool),
		aiSearch: aiSearch,
	}
}

func (e *Entity) Name() string {
	return "search"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/files", e.SearchFiles)
	r.Get("/ai", e.AISearchFiles)
}
