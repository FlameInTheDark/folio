package webdav

import (
	"strings"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/database/users"
	webdavsvc "github.com/FlameInTheDark/folio/internal/webdav"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	admin   *adminservice.Service
	creds   *webdavsvc.CredentialStore
	users   *users.Queries
	baseURL string
}

func New(pool *pgxpool.Pool, adminService *adminservice.Service, creds *webdavsvc.CredentialStore) *Entity {
	baseURL := ""
	if adminService != nil {
		baseURL = strings.TrimRight(adminService.PublicURL(), "/")
	}
	return &Entity{
		admin:   adminService,
		creds:   creds,
		users:   users.New(pool),
		baseURL: baseURL,
	}
}

func (e *Entity) Name() string {
	return "webdav"
}

func (e *Entity) Register(r fiber.Router) {
	r.Get("/status", e.Status)
	r.Get("/credentials", e.ListCredentials)
	r.Post("/credentials", e.CreateCredential)
	r.Delete("/credentials/:id<int>", e.DeleteCredential)
}
