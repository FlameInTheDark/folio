package nodes

import (
	"github.com/FlameInTheDark/filo/internal/database/nodes"
	fs "github.com/FlameInTheDark/filo/internal/storage"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	nodes   *nodes.Queries
	storage fs.Storage
	id      *snowflake.Node
}

func New(pool *pgxpool.Pool, storage fs.Storage, id *snowflake.Node) *Entity {
	return &Entity{
		nodes:   nodes.New(pool),
		storage: storage,
		id:      id,
	}
}

func (e *Entity) Name() string {
	return "nodes"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/root", e.GetRoot)
	r.Get("/root/children", e.ListRootChildren)
	r.Post("/folders", e.CreateFolder)
	r.Get("/:id<int>/children", e.ListChildren)
	r.Get("/:id<int>/ancestors", e.Ancestors)
}

