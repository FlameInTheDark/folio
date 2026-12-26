package users

import (
	"github.com/FlameInTheDark/folio/internal/cache"
	chatdb "github.com/FlameInTheDark/folio/internal/database/chat"
	dbfiles "github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/settings"
	storageusage "github.com/FlameInTheDark/folio/internal/database/storageeusage"
	"github.com/FlameInTheDark/folio/internal/database/users"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	users    *users.Queries
	settings *settings.Queries
	files    *dbfiles.Queries
	chat     *chatdb.Queries
	storage  *storageusage.Queries
	cache    *cache.Cache
}

func New(pool *pgxpool.Pool) *Entity {
	return &Entity{
		users:    users.New(pool),
		settings: settings.New(pool),
		files:    dbfiles.New(pool),
		chat:     chatdb.New(pool),
		storage:  storageusage.New(pool),
	}
}

func (e *Entity) SetCache(c *cache.Cache) {
	e.cache = c
}

func (e *Entity) Name() string {
	return "users"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/me", e.GetMe)
	r.Get("/:id<int>", e.GetUserById)
	r.Patch("/me", e.UpdateUserProfile)

	r.Put("/me/avatar", e.UploadAvatar)
	r.Delete("/me/avatar", e.RemoveAvatar)

	r.Get("/me/settings", e.GetSettings)
	r.Patch("/me/settings", e.SetSettings)
}
