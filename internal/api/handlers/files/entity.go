package files

import (
	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	archivepkg "github.com/FlameInTheDark/folio/internal/archive"
	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/FlameInTheDark/folio/internal/metadata"
	"github.com/FlameInTheDark/folio/internal/notifications"
	"github.com/FlameInTheDark/folio/internal/queue"
	fs "github.com/FlameInTheDark/folio/internal/storage"
	wopisvc "github.com/FlameInTheDark/folio/internal/wopi"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	pool          *pgxpool.Pool
	admin         *adminservice.Service
	nodes         *nodes.Queries
	files         *files.Queries
	storage       fs.Storage
	queue         queue.Queue
	ingestQueue   queue.Queue
	metadataQueue queue.Queue
	id            *snowflake.Node
	wopi          *wopisvc.Service
	notifier      *notifications.Service
	archives      *archivepkg.Service
	drive         *drive.Service
	meta          *metadata.Service
	cache         *cache.Cache
}

func New(pool *pgxpool.Pool, storage fs.Storage, tasks queue.Queue, ingestTasks queue.Queue, id *snowflake.Node, adminService *adminservice.Service, driveService *drive.Service) *Entity {
	if driveService == nil {
		driveService = drive.New(pool, storage, tasks, ingestTasks, id, adminService)
	}
	return &Entity{
		pool:        pool,
		admin:       adminService,
		nodes:       nodes.New(pool),
		storage:     storage,
		queue:       tasks,
		ingestQueue: ingestTasks,
		files:       files.New(pool),
		id:          id,
		archives:    archivepkg.NewService(storage),
		drive:       driveService,
	}
}

func (e *Entity) SetWOPI(service *wopisvc.Service) {
	e.wopi = service
}

func (e *Entity) SetNotifications(service *notifications.Service) {
	e.notifier = service
}

func (e *Entity) SetCache(c *cache.Cache) {
	e.cache = c
	if e.archives != nil {
		e.archives.SetCache(c)
	}
	if e.drive != nil {
		e.drive.SetCache(c)
	}
}

func (e *Entity) SetMetadata(service *metadata.Service) {
	e.meta = service
}

func (e *Entity) SetMetadataQueue(q queue.Queue) {
	e.metadataQueue = q
}

func (e *Entity) Name() string {
	return "files"
}

func (e *Entity) Register(r fiber.Router) {
	r.Post("/uploads", e.StartUpload)
	r.Post("/nodes", e.CreateFile)
	r.Post("/uploads/:id<int>/complete", e.CompleteUpload)
	r.Delete("/uploads/:id<int>", e.AbortUpload)
	r.Post("/index", e.ReindexFiles)
	r.Get("/nodes/:id<int>/download", e.Download)
	r.Get("/nodes/:id<int>/archive", e.GetArchiveStructure)
	r.Get("/nodes/:id<int>/metadata", e.GetFileMetadata)
	r.Post("/nodes/:id<int>/metadata/refresh", e.RefreshFileMetadata)
	r.Post("/nodes/:id<int>/index", e.IndexFile)
	r.Get("/editor/capabilities", e.EditorCapabilities)
	r.Post("/nodes/:id<int>/wopi/open", e.OpenWopi)
	r.Get("/nodes/:id<int>/text", e.GetTextFile)
	r.Put("/nodes/:id<int>/text", e.SaveTextFile)
}
