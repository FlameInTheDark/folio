package nodes

import (
	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/cache"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	"github.com/FlameInTheDark/folio/internal/drive"
	"github.com/FlameInTheDark/folio/internal/notifications"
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
	files       *dbfiles.Queries
	storage     fs.Storage
	queue       queue.Queue
	ingestQueue queue.Queue
	id          *snowflake.Node
	notifier    *notifications.Service
	drive       *drive.Service
	cache       *cache.Cache
}

func New(pool *pgxpool.Pool, storage fs.Storage, tasks queue.Queue, ingestTasks queue.Queue, id *snowflake.Node, adminService *adminservice.Service, driveService *drive.Service) *Entity {
	if driveService == nil {
		driveService = drive.New(pool, storage, tasks, ingestTasks, id, adminService)
	}
	return &Entity{
		pool:        pool,
		admin:       adminService,
		nodes:       nodes.New(pool),
		files:       dbfiles.New(pool),
		storage:     storage,
		queue:       tasks,
		ingestQueue: ingestTasks,
		id:          id,
		drive:       driveService,
	}
}

func (e *Entity) SetNotifications(service *notifications.Service) {
	e.notifier = service
}

func (e *Entity) SetCache(c *cache.Cache) {
	e.cache = c
	if e.drive != nil {
		e.drive.SetCache(c)
	}
}

func (e *Entity) Name() string {
	return "nodes"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/root", e.GetRoot)
	r.Get("/root/children", e.ListRootChildren)
	r.Get("/shared", e.ListSharedNodes)
	r.Post("/folders", e.CreateFolder)
	r.Post("/folders/by-ids", e.GetFoldersByIDs)
	r.Post("/files/by-ids", e.GetFilesByIDs)
	r.Get("/recent-files", e.ListRecentFiles)
	r.Put("/recent-files/:id<int>", e.RecordRecentFile)
	r.Get("/favorite-folders", e.ListFavoriteFolders)
	r.Put("/favorite-folders/:id<int>", e.AddFavoriteFolder)
	r.Delete("/favorite-folders/:id<int>", e.RemoveFavoriteFolder)
	r.Get("/starred", e.ListStarredNodes)
	r.Put("/starred/:id<int>", e.AddStarredNode)
	r.Delete("/starred/:id<int>", e.RemoveStarredNode)
	r.Get("/trash", e.ListTrash)
	r.Post("/trash", e.TrashNodes)
	r.Post("/trash/restore", e.RestoreNodes)
	r.Post("/trash/purge", e.PurgeNodes)
	r.Get("/:id<int>", e.GetNode)
	r.Get("/:id<int>/children", e.ListChildren)
	r.Get("/:id<int>/ancestors", e.Ancestors)
	r.Get("/:id<int>/shares", e.ListNodeShares)
	r.Put("/:id<int>/shares", e.UpdateNodeShare)
	r.Delete("/:id<int>/shares/:userId<int>", e.RemoveNodeShare)
	r.Get("/:id<int>/description", e.GetFileDescription)
	r.Put("/:id<int>/description/user", e.UpdateUserDescription)
	r.Put("/:id<int>/description/ai", e.EditAIDescription)
	r.Delete("/:id<int>/description/ai", e.DeleteAIDescription)
	r.Post("/:id<int>/description/ai/regenerate", e.RegenerateAIDescription)
	r.Get("/:id<int>/ingestion-policy", e.GetIngestionPolicy)
	r.Put("/:id<int>/ingestion-policy", e.UpdateIngestionPolicy)
	r.Get("/:id<int>/share-links", e.ListShareLinks)
	r.Post("/:id<int>/share-links", e.CreateShareLink)
	r.Delete("/:id<int>/share-links/:linkId<int>", e.DeleteShareLink)
}
