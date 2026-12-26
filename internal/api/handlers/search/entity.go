package search

import (
	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/filesearch"
	searchengine "github.com/FlameInTheDark/folio/internal/search"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	search   searchengine.Engine
	nodes    *nodes.Queries
	aiSearch *filesearch.Service
	cache    *cache.Cache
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

func (e *Entity) SetCache(c *cache.Cache) {
	e.cache = c
}

func (e *Entity) Name() string {
	return "search"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/files", e.SearchFiles)
	r.Get("/ai", e.AISearchFiles)
}
