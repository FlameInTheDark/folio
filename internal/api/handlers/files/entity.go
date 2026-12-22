package files

import (
	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/queue"
	fs "github.com/FlameInTheDark/folio/internal/storage"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	pool        *pgxpool.Pool
	admin       *adminservice.Service
	nodes       *nodes.Queries
	files       *files.Queries
	storage     fs.Storage
	queue       queue.Queue
	ingestQueue queue.Queue
	id          *snowflake.Node
}

func New(pool *pgxpool.Pool, storage fs.Storage, tasks queue.Queue, ingestTasks queue.Queue, id *snowflake.Node, adminService *adminservice.Service) *Entity {
	return &Entity{
		pool:        pool,
		admin:       adminService,
		nodes:       nodes.New(pool),
		storage:     storage,
		queue:       tasks,
		ingestQueue: ingestTasks,
		files:       files.New(pool),
		id:          id,
	}
}

func (e *Entity) Name() string {
	return "files"
}

func (e *Entity) Register(r fiber.Router) {
	r.Post("/uploads", e.StartUpload)
	r.Post("/uploads/:id<int>/complete", e.CompleteUpload)
	r.Delete("/uploads/:id<int>", e.AbortUpload)
	r.Post("/index", e.ReindexFiles)
	r.Get("/nodes/:id<int>/download", e.Download)
	r.Post("/nodes/:id<int>/index", e.IndexFile)
}
