package wopi

import (
	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	dbsusers "github.com/FlameInTheDark/folio/internal/database/users"
	"github.com/FlameInTheDark/folio/internal/queue"
	fs "github.com/FlameInTheDark/folio/internal/storage"
	wopisvc "github.com/FlameInTheDark/folio/internal/wopi"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	pool          *pgxpool.Pool
	nodes         *nodes.Queries
	files         *dbfiles.Queries
	users         *dbsusers.Queries
	storage       fs.Storage
	admin         *adminservice.Service
	service       *wopisvc.Service
	id            *snowflake.Node
	queue         queue.Queue
	ingestQueue   queue.Queue
	metadataQueue queue.Queue
}

func New(pool *pgxpool.Pool, store fs.Storage, service *wopisvc.Service, adminService *adminservice.Service, id *snowflake.Node, tasks, ingestTasks, metadataTasks queue.Queue) *Entity {
	return &Entity{
		pool:          pool,
		nodes:         nodes.New(pool),
		files:         dbfiles.New(pool),
		users:         dbsusers.New(pool),
		storage:       store,
		admin:         adminService,
		service:       service,
		id:            id,
		queue:         tasks,
		ingestQueue:   ingestTasks,
		metadataQueue: metadataTasks,
	}
}

func (e *Entity) Name() string {
	return ""
}

func (e *Entity) Register(r fiber.Router) {
	if e.service == nil || !e.service.Enabled() {
		return
	}
	r.Get("/wopi/files/:id<int>", e.CheckFileInfo)
	r.Get("/wopi/files/:id<int>/contents", e.GetFile)
	r.Post("/wopi/files/:id<int>/contents", e.PutFile)
	r.Post("/wopi/files/:id<int>", e.CheckFile)
}
