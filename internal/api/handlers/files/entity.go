package files

import (
	"github.com/FlameInTheDark/filo/internal/database/files"
	"github.com/FlameInTheDark/filo/internal/database/nodes"
	fs "github.com/FlameInTheDark/filo/internal/storage"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	pool    *pgxpool.Pool
	nodes   *nodes.Queries
	files   *files.Queries
	storage fs.Storage
	id      *snowflake.Node
}

func New(pool *pgxpool.Pool, storage fs.Storage, id *snowflake.Node) *Entity {
	return &Entity{
		pool:    pool,
		nodes:   nodes.New(pool),
		storage: storage,
		files:   files.New(pool),
		id:      id,
	}
}

func (e *Entity) Name() string {
	return "files"
}

func (e *Entity) Register(r fiber.Router) {
	r.Post("/uploads", e.StartUpload)
	r.Post("/uploads/:id<int>/complete", e.CompleteUpload)
	r.Delete("/uploads/:id<int>", e.AbortUpload)
	r.Get("/nodes/:id<int>/download", e.Download)
}
