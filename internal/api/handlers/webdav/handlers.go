package webdav

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	adminservice "github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/users"
	webdavsvc "github.com/FlameInTheDark/folio/internal/webdav"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Entity struct {
	pool    *pgxpool.Pool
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
	return &Entity{pool: pool, admin: adminService, creds: creds, users: users.New(pool), baseURL: baseURL}
}

func (e *Entity) Name() string { return "webdav" }

func (e *Entity) Register(r fiber.Router) {
	r.Get("/status", e.Status)
	r.Get("/credentials", e.ListCredentials)
	r.Post("/credentials", e.CreateCredential)
	r.Delete("/credentials/:id<int>", e.DeleteCredential)
}

type StatusResponse struct {
	Enabled  bool   `json:"enabled"`
	URL      string `json:"url"`
	Username string `json:"username"`
}

type CredentialItem struct {
	ID         string     `json:"id" example:"7284105190000001024"`
	Label      string     `json:"label" example:"Work laptop"`
	ReadOnly   bool       `json:"read_only"`
	CreatedAt  time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty" swaggertype:"string" format:"date-time"`
}

type CredentialListResponse struct {
	Items []CredentialItem `json:"items"`
}

type CreateCredentialRequest struct {
	Label    string `json:"label" example:"Work laptop"`
	ReadOnly bool   `json:"read_only" example:"false"`
}

type CreateCredentialResponse struct {
	ID         string     `json:"id" example:"7284105190000001024"`
	Label      string     `json:"label" example:"Work laptop"`
	ReadOnly   bool       `json:"read_only"`
	CreatedAt  time.Time  `json:"created_at" swaggertype:"string" format:"date-time"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty" swaggertype:"string" format:"date-time"`
	Password   string     `json:"password" example:"folio_dav_..."`
	URL        string     `json:"url" example:"https://folio.example.com/dav/"`
	Username   string     `json:"username" example:"user@example.com"`
}

func (e *Entity) enabled(ctx context.Context) bool {
	if e.admin == nil {
		return false
	}
	settings, err := e.admin.GetSettings(ctx)
	if err != nil {
		return false
	}
	return settings.WebDAV.Enabled
}

func toCredentialItem(c webdavsvc.Credential) CredentialItem {
	return CredentialItem{
		ID: strconv.FormatInt(c.ID, 10), Label: c.Label, ReadOnly: c.ReadOnly,
		CreatedAt: c.CreatedAt, LastUsedAt: c.LastUsedAt,
	}
}

// Status returns WebDAV availability and connection details
// @ID getWebDAVStatus
// @Summary      Get WebDAV connection status
// @Description  Returns whether WebDAV is enabled and the connection URL and username for the signed-in member.
// @Tags         webdav
// @Produce      json
// @Success      200 {object} StatusResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /webdav/status [get]
func (e *Entity) Status(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	user, err := e.users.GetUserByID(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to load user")
	}
	return c.JSON(StatusResponse{
		Enabled: e.enabled(c.Context()), URL: e.baseURL + "/dav/", Username: user.Email,
	})
}

// ListCredentials lists WebDAV app passwords
// @ID listWebDAVCredentials
// @Summary      List WebDAV app passwords
// @Description  Lists the current member's WebDAV app passwords without secret values.
// @Tags         webdav
// @Produce      json
// @Success      200 {object} CredentialListResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /webdav/credentials [get]
func (e *Entity) ListCredentials(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	rows, err := e.creds.List(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to list WebDAV passwords")
	}
	items := make([]CredentialItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, toCredentialItem(row))
	}
	return c.JSON(CredentialListResponse{Items: items})
}

// CreateCredential creates a WebDAV app password
// @ID createWebDAVCredential
// @Summary      Create WebDAV app password
// @Description  Creates a per-device WebDAV password. The password is returned only once.
// @Tags         webdav
// @Accept       json
// @Produce      json
// @Param        request body CreateCredentialRequest true "WebDAV app password details"
// @Success      201 {object} CreateCredentialResponse
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /webdav/credentials [post]
func (e *Entity) CreateCredential(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	if !e.enabled(c.Context()) {
		return api.Error(c, fiber.StatusNotFound, "WebDAV is disabled")
	}
	param := new(CreateCredentialRequest)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid request")
	}
	cred, password, err := e.creds.Create(c.Context(), uid, param.Label, param.ReadOnly)
	if err != nil {
		if errors.Is(err, webdavsvc.ErrCredential) {
			return api.Error(c, fiber.StatusBadRequest, "enter a label between 1 and 80 characters")
		}
		return api.Error(c, fiber.StatusInternalServerError, "unable to create WebDAV password")
	}
	user, err := e.users.GetUserByID(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to load user")
	}
	item := toCredentialItem(cred)
	return c.Status(fiber.StatusCreated).JSON(CreateCredentialResponse{
		ID: item.ID, Label: item.Label, ReadOnly: item.ReadOnly, CreatedAt: item.CreatedAt,
		LastUsedAt: item.LastUsedAt, Password: password,
		URL: e.baseURL + "/dav/", Username: user.Email,
	})
}

// DeleteCredential revokes a WebDAV app password
// @ID deleteWebDAVCredential
// @Summary      Revoke WebDAV app password
// @Description  Permanently revokes one of the current member's WebDAV app passwords.
// @Tags         webdav
// @Produce      json
// @Param        id path string true "Credential id"
// @Success      204
// @Failure      400 {object} api.ApiErrorResponse
// @Failure      401 {object} api.ApiErrorResponse
// @Failure      404 {object} api.ApiErrorResponse
// @Failure      500 {object} api.ApiErrorResponse
// @Router       /webdav/credentials/{id} [delete]
func (e *Entity) DeleteCredential(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, "invalid id")
	}
	deleted, err := e.creds.Delete(c.Context(), uid, id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, "unable to revoke WebDAV password")
	}
	if !deleted {
		return api.Error(c, fiber.StatusNotFound, "WebDAV password not found")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
