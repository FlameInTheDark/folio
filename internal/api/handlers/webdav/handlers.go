package webdav

import (
	"context"
	"errors"
	"strconv"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	webdavsvc "github.com/FlameInTheDark/folio/internal/webdav"
	"github.com/gofiber/fiber/v3"
)

func (e *Entity) featureStatus(ctx context.Context) (webdavEnabled, calendarEnabled bool) {
	if e.admin == nil {
		return false, false
	}
	settings, err := e.admin.GetSettings(ctx)
	if err != nil {
		return false, false
	}
	return settings.WebDAV.Enabled, settings.Calendar.Enabled
}

func (e *Entity) enabled(ctx context.Context) bool {
	webdavEnabled, calendarEnabled := e.featureStatus(ctx)
	return webdavEnabled || calendarEnabled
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
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToLoadUser)
	}
	webdavEnabled, calendarEnabled := e.featureStatus(c.Context())
	return c.JSON(StatusResponse{
		Enabled:         webdavEnabled || calendarEnabled,
		WebDAVEnabled:   webdavEnabled,
		CalendarEnabled: calendarEnabled,
		URL:             e.baseURL + "/dav/",
		CalDAVURL:       e.baseURL + "/caldav/",
		Username:        user.Email,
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
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToListCredentials)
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
		return api.Error(c, fiber.StatusNotFound, ErrDisabled)
	}
	param := new(CreateCredentialRequest)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}
	cred, password, err := e.creds.Create(c.Context(), uid, param.Label, param.ReadOnly)
	if err != nil {
		if errors.Is(err, webdavsvc.ErrCredential) {
			return api.Error(c, fiber.StatusBadRequest, ErrInvalidLabel)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToCreateCredential)
	}
	user, err := e.users.GetUserByID(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToLoadUser)
	}
	item := toCredentialItem(cred)
	return c.Status(fiber.StatusCreated).JSON(CreateCredentialResponse{
		ID:         item.ID,
		Label:      item.Label,
		ReadOnly:   item.ReadOnly,
		CreatedAt:  item.CreatedAt,
		LastUsedAt: item.LastUsedAt,
		Password:   password,
		URL:        e.baseURL + "/dav/",
		CalDAVURL:  e.baseURL + "/caldav/",
		Username:   user.Email,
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
	if err != nil || id <= 0 {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidID)
	}
	deleted, err := e.creds.Delete(c.Context(), uid, id)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRevokeCredential)
	}
	if !deleted {
		return api.Error(c, fiber.StatusNotFound, ErrCredentialNotFound)
	}
	return c.SendStatus(fiber.StatusNoContent)
}
