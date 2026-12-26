package users

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"strconv"

	"github.com/FlameInTheDark/folio/internal/api"
	"github.com/FlameInTheDark/folio/internal/api/auth"
	"github.com/FlameInTheDark/folio/internal/database/settings"
	"github.com/FlameInTheDark/folio/internal/database/users"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"golang.org/x/image/webp"
)

// GetUserById returns user by ID
// @ID getUserByID
// @Summary      Returns user data by ID
// @Description  Returns user data by ID
// @Tags         users
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "User ID"
// @Success      200     {object}   users.ResponseUserById        "User found"
//
//	@Failure		401		{object}	api.ApiErrorResponse	"Unauthorized"
//
// @Failure      400     {object}  api.ApiErrorResponse          "Incorrect user ID"
// @Failure		404		{object}	api.ApiErrorResponse	"User not found"
// @Failure		500		{object}	api.ApiErrorResponse	"Error during request"
// @Router       /users/{id} [get]
func (e *Entity) GetUserById(c fiber.Ctx) error {
	param := new(RequestUserById)
	if err := c.Bind().URI(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrIncorrectUserID)
	}

	user, err := e.users.GetUserByID(c.Context(), param.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.Error(c, fiber.StatusNotFound, ErrUserNotFound)
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetUser)
	}

	return c.JSON(ResponseUserById{ResponseUser: responseUser(user)})
}

func responseUser(user users.User) ResponseUser {
	return ResponseUser{
		ID:          user.ID,
		Name:        user.Name,
		Avatar:      user.Avatar,
		SystemAdmin: user.SystemAdmin,
		CreatedAt:   user.CreatedAt.Time,
	}
}

// GetMe returns current user
// @ID getMe
// @Summary      Returns current user data
// @Description  Returns current user data
// @Tags         users
// @Accept       json
// @Produce      json
// @Success      200     {object}   users.ResponseUser        "User found"
//
//	@Failure		401		{object}	api.ApiErrorResponse	"Unauthorized"
//
// @Failure		500		{object}	api.ApiErrorResponse	"Unable to get user data"
// @Router       /users/me [get]
func (e *Entity) GetMe(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	user, err := e.users.GetUserByID(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetUser)
	}
	resp := responseUser(user)
	resp.MFARequired = auth.MFARequiredFrom(c)
	usage, err := e.storage.GetUserStorageUsage(c.Context(), uid)
	switch {
	case err == nil:
		resp.UsedBytes, resp.QuotaBytes = &usage.UsedBytes, usage.QuotaBytes
	case !errors.Is(err, pgx.ErrNoRows):
		slog.Warn("unable to get storage usage", slog.String("error", err.Error()))
	}
	return c.JSON(resp)
}

// UpdateUserProfile updates current user profile
// @ID updateUserProfile
// @Summary      Updates user profile data
// @Description  Updates user profile data
// @Tags         users
// @Accept       json
// @Produce      json
// @Param		request body users.RequestUpdateUserProfile true "User profile data to update"
// @Success      200     {object}   users.ResponseUser        "User data"
//
//	@Failure		401		{object}	api.ApiErrorResponse	"Unauthorized"
//
// @Failure		400		{object}	api.ApiErrorResponse	"Bad request"
// @Failure		500		{object}	api.ApiErrorResponse	"Unable to update user"
// @Router       /users/me [patch]
func (e *Entity) UpdateUserProfile(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)
	param := new(RequestUpdateUserProfile)

	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}

	req := users.UpdateUserParams{ID: uid}
	if param.Name != nil {
		req.Name = param.Name
	}

	u, err := e.users.UpdateUser(c.Context(), req)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdateUser)
	}
	return c.JSON(responseUser(u))
}

// RemoveAvatar removes avatar from user profile
// @ID removeUserAvatar
// @Summary      Removes avatar from user profile
// @Description  Removes avatar from user profile
// @Tags         users
// @Accept       json
// @Produce      json
// @Success      200     {object}   users.ResponseUser        "User data"
//
//	@Failure		401		{object}	api.ApiErrorResponse	"Unauthorized"
//
// @Failure		500		{object}	api.ApiErrorResponse	"Unable to remove user avatar"
// @Router       /users/me/avatar [delete]
func (e *Entity) RemoveAvatar(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	u, err := e.users.RemoveAvatar(c.Context(), uid)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToRemoveAvatar)
	}
	return c.JSON(responseUser(u))
}

// UploadAvatar uploads user avatar
// @ID uploadUserAvatar
// @Summary     Upload avatar
// @Description Upload a static WebP avatar, max 256 KB and 512x512 px
// @Tags        users
// @Param       request body UploadAvatarRequest true "WebP image"
// @Accept      multipart/form-data
// @Produce     json
// @Success     204 "Avatar saved"
// @Failure     400 {object} api.ApiErrorResponse "Missing file, invalid image or dimensions too large"
// @Failure     401 {object} api.ApiErrorResponse "Unauthorized"
// @Failure     413 {object} api.ApiErrorResponse "File is larger than 256 KB"
// @Failure     415 {object} api.ApiErrorResponse "Not a WebP image"
// @Failure     500 {object} api.ApiErrorResponse "Internal server error"
// @Router      /users/me/avatar [put]
func (e *Entity) UploadAvatar(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	fh, err := c.FormFile("avatar")
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrAvatarIsRequired)
	}
	if fh.Size > maxAvatarSize {
		return api.Error(c, fiber.StatusRequestEntityTooLarge, ErrAvatarIsTooLarge)
	}

	f, err := fh.Open()
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxAvatarSize+1))
	if err != nil {
		return err
	}
	if len(data) > maxAvatarSize {
		return api.Error(c, fiber.StatusRequestEntityTooLarge, ErrAvatarIsTooLarge)
	}

	cfg, err := webp.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return api.Error(c, fiber.StatusUnsupportedMediaType, ErrIncorrectAvatarFormat)
	}
	if cfg.Width > maxAvatarSide || cfg.Height > maxAvatarSide {
		return api.Error(c, fiber.StatusBadRequest, ErrAvatarDimensionsAreTooLarge)
	}

	if _, err := webp.Decode(bytes.NewReader(data)); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrInvalidAvatarImage)
	}

	encoded := base64.StdEncoding.EncodeToString(data)
	req := users.SetAvatarParams{
		ID:     uid,
		Avatar: &encoded,
	}
	u, err := e.users.SetAvatar(c.Context(), req)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToSetAvatar)
	}

	return c.JSON(responseUser(u))
}

// GetSettings returns current user settings
// @ID getSettings
// @Summary      Returns current user settings
// @Description  Returns current user settings
// @Tags         users
// @Accept       json
// @Produce      json
// @Success      200     {object}   users.ResponseUserSettings        "User settings"
//
//	@Failure		401		{object}	api.ApiErrorResponse	"Unauthorized"
//
// @Failure		500		{object}	api.ApiErrorResponse	"Unable to get user settings"
// @Router       /users/me/settings [get]
func (e *Entity) GetSettings(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	s, err := e.settings.GetUserSettings(c.Context(), uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return c.JSON(ResponseUserSettings{
				Settings: defaultSettings,
				Version:  math.MaxInt32,
			})
		}
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetUserSettings)
	}
	settings := defaultSettings
	err = json.Unmarshal(s.Settings, &settings)
	if err != nil {
		slog.Error(ErrUnableToParseUserSettings, slog.Any("settings", string(s.Settings)))
		return c.JSON(ResponseUserSettings{
			Settings: defaultSettings,
			Version:  math.MaxInt32,
		})
	}
	settings = settings.Normalize()

	return c.JSON(ResponseUserSettings{
		Settings: settings,
		Version:  s.Version,
	})
}

// SetSettings set user settings
// @ID setUserSettings
// @Summary      Set user settings
// @Description  Set user settings
// @Tags         users
// @Accept       json
// @Produce      json
// @Param		request body users.RequestUserSettings true "User settings to set"
// @Success      200     {object}   users.ResponseUserSettings        "User settings"
//
//	@Failure		401		{object}	api.ApiErrorResponse	"Unauthorized"
//
// @Failure		400		{object}	api.ApiErrorResponse	"Bad request"
// @Failure		500		{object}	api.ApiErrorResponse	"Unable to set settings"
// @Router       /users/me/settings [patch]
func (e *Entity) SetSettings(c fiber.Ctx) error {
	uid := auth.UserIDFrom(c)

	param := new(RequestUserSettings)
	if err := c.Bind().Body(param); err != nil {
		return api.Error(c, fiber.StatusBadRequest, ErrBadRequest)
	}

	param.Settings = param.Settings.Normalize()
	err := param.Settings.Validate()
	if err != nil {
		return api.Error(c, fiber.StatusBadRequest, err.Error())
	}

	data, err := json.Marshal(param.Settings)
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToParseUserSettings)
	}

	previous := defaultSettings
	if existing, err := e.settings.GetUserSettings(c.Context(), uid); err == nil {
		var parsed UserSettings
		if err := json.Unmarshal(existing.Settings, &parsed); err == nil {
			previous = parsed.Normalize()
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToGetUserSettings)
	}

	ns, err := e.settings.SetUserSettings(c.Context(), settings.SetUserSettingsParams{
		UserID:   uid,
		Settings: data,
	})
	if err != nil {
		return api.Error(c, fiber.StatusInternalServerError, ErrUnableToUpdateUserSettings)
	}

	if previous.AI.IndexFileContent != param.Settings.AI.IndexFileContent {
		if err := e.files.RequeueUserFileIndexEvents(c.Context(), uid); err != nil {
			slog.Error("unable to requeue file indexing", slog.String("error", err.Error()))
		}
	}
	if previous.AI.SaveSearchHistory && !param.Settings.AI.SaveSearchHistory {
		if err := e.chat.DeleteUserConversations(c.Context(), uid); err != nil {
			slog.Error("unable to clear AI history", slog.String("error", err.Error()))
		}
	}

	if e.cache != nil {
		e.cache.Delete(c.Context(), "userprefs:row:"+strconv.FormatInt(uid, 10))
	}
	return c.JSON(ResponseUserSettings{
		Settings: param.Settings,
		Version:  ns.Version,
	})
}
