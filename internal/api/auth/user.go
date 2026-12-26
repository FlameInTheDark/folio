package auth

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/admin"
	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/FlameInTheDark/folio/internal/database/users"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	ory "github.com/ory/client-go"
)

const (
	userIDKey      = "app.user_id"
	systemAdminKey = "app.system_admin"
	mfaRequiredKey = "app.mfa_required"
)

// ResolveUser looks up the local user created by the Kratos registration
// webhook and stores its snowflake ID and system-admin flag in the request locals.
// It also enforces disabled accounts, session lifetime, and records whether MFA
// is required for this request.
func ResolveUser(store users.Querier, settings *admin.Service, kratosAdmin *KratosAdmin, cacheStore *cache.Cache) fiber.Handler {
	return func(c fiber.Ctx) error {
		if fiber.Locals[bool](c, authResolvedKey) {
			return c.Next()
		}
		if IsShareLinkRequest(c) {
			s := SessionFrom(c)
			if s == nil || s.Identity == nil {
				return c.Next()
			}
			var kratosID pgtype.UUID
			if err := kratosID.Scan(s.Identity.Id); err != nil {
				return c.Next()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			user, err := store.GetUserByKratosID(ctx, kratosID)
			if err == nil && !user.DisabledAt.Valid {
				c.Locals(userIDKey, user.ID)
				c.Locals(systemAdminKey, user.SystemAdmin)
				if credentialKey := credentialCacheKey(c); cacheStore != nil && credentialKey != "" {
					cacheStore.SetJSON(ctx, authContextCacheKey(ctx, cacheStore, credentialKey), cachedAuthContext{
						UserID:      user.ID,
						SystemAdmin: user.SystemAdmin,
					}, authCacheTTL)
				}
			}
			return c.Next()
		}
		if IsPublicRequest(c) {
			return c.Next()
		}
		s := SessionFrom(c)
		if s == nil || s.Identity == nil {
			return unauthorized(c)
		}

		var kratosID pgtype.UUID
		if err := kratosID.Scan(s.Identity.Id); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "db error"})
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		user, err := store.GetUserByKratosID(ctx, kratosID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return unauthorized(c)
			}
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "db error"})
		}
		if user.DisabledAt.Valid {
			if kratosAdmin != nil && s.Id != "" {
				revokeCtx, revokeCancel := context.WithTimeout(context.Background(), 3*time.Second)
				_ = kratosAdmin.DisableSession(revokeCtx, s.Id)
				revokeCancel()
			}
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "account disabled"})
		}

		mfaRequired := false
		if settings != nil {
			cfg, settingsErr := settings.GetSettings(ctx)
			if settingsErr != nil {
				slog.Warn("unable to load instance settings during auth", slog.String("error", settingsErr.Error()))
			} else {
				if sessionExpired(s, cfg.Security.SessionLifetimeHours, time.Now()) {
					if kratosAdmin != nil && s.Id != "" {
						revokeCtx, revokeCancel := context.WithTimeout(context.Background(), 3*time.Second)
						_ = kratosAdmin.DisableSession(revokeCtx, s.Id)
						revokeCancel()
					}
					return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "session expired"})
				}
				mfaRequired = cfg.Security.RequireMFA && !sessionHasAAL2(s)
			}
		}

		c.Locals(userIDKey, user.ID)
		c.Locals(systemAdminKey, user.SystemAdmin)
		c.Locals(mfaRequiredKey, mfaRequired)
		c.Locals(authResolvedKey, true)
		if credentialKey := credentialCacheKey(c); cacheStore != nil && credentialKey != "" {
			cacheStore.SetJSON(ctx, authContextCacheKey(ctx, cacheStore, credentialKey), cachedAuthContext{
				UserID:      user.ID,
				SystemAdmin: user.SystemAdmin,
				MFARequired: mfaRequired,
			}, authCacheTTL)
		}
		return c.Next()
	}
}

func sessionHasAAL2(s *ory.Session) bool {
	if s == nil || s.AuthenticatorAssuranceLevel == nil {
		return false
	}
	return *s.AuthenticatorAssuranceLevel == ory.AUTHENTICATORASSURANCELEVEL_AAL2 ||
		*s.AuthenticatorAssuranceLevel == ory.AUTHENTICATORASSURANCELEVEL_AAL3
}

func sessionExpired(s *ory.Session, lifetimeHours int, now time.Time) bool {
	if s == nil || lifetimeHours <= 0 {
		return false
	}
	var issued time.Time
	if s.IssuedAt != nil {
		issued = *s.IssuedAt
	} else if s.AuthenticatedAt != nil {
		issued = *s.AuthenticatedAt
	}
	if issued.IsZero() {
		return false
	}
	return now.Sub(issued) > time.Duration(lifetimeHours)*time.Hour
}

func UserIDFrom(c fiber.Ctx) int64 {
	return fiber.Locals[int64](c, userIDKey)
}

func IsSystemAdminFrom(c fiber.Ctx) bool {
	return fiber.Locals[bool](c, systemAdminKey)
}

func MFARequiredFrom(c fiber.Ctx) bool {
	return fiber.Locals[bool](c, mfaRequiredKey)
}

// RequireMFA blocks normal application endpoints when an administrator requires
// two-step sign-in and the current Kratos session is still AAL1. Profile and
// security setting endpoints remain available so the user can enroll TOTP.
func RequireMFA() fiber.Handler {
	return func(c fiber.Ctx) error {
		if IsPublicRequest(c) || mfaAllowedPath(c.Method(), c.Path()) {
			return c.Next()
		}
		if MFARequiredFrom(c) {
			return mfaRequired(c)
		}
		return c.Next()
	}
}

func mfaAllowedPath(method, rawPath string) bool {
	path := strings.TrimSuffix(rawPath, "/")
	switch {
	case path == "/api/v1/users/me" && (method == fiber.MethodGet || method == fiber.MethodPatch):
		return true
	case path == "/api/v1/users/me/settings" && (method == fiber.MethodGet || method == fiber.MethodPatch):
		return true
	case path == "/api/v1/users/me/avatar" && (method == fiber.MethodPut || method == fiber.MethodDelete):
		return true
	default:
		return false
	}
}

// RequireSystemAdmin blocks requests from users who do not have the
// system_admin flag. It must run after ResolveUser.
func RequireSystemAdmin() fiber.Handler {
	return func(c fiber.Ctx) error {
		if !IsSystemAdminFrom(c) {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "forbidden"})
		}
		return c.Next()
	}
}
