package auth

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/cache"
	"github.com/gofiber/fiber/v3"
	ory "github.com/ory/client-go"
)

const (
	sessionKey      = "kratos.session"
	authResolvedKey = "auth.resolved"
	authCacheTTL    = 20 * time.Second
)

type cachedAuthContext struct {
	UserID      int64 `json:"user_id"`
	SystemAdmin bool  `json:"system_admin"`
	MFARequired bool  `json:"mfa_required"`
}

func credentialCacheKey(c fiber.Ctx) string {
	if token, ok := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer "); ok && token != "" {
		return cache.HashString("bearer", token)
	}
	if cookie := c.Get(fiber.HeaderCookie); cookie != "" {
		return cache.HashString("cookie", cookie)
	}
	return ""
}

func authContextCacheKey(ctx context.Context, cacheStore *cache.Cache, credentialKey string) string {
	version := cacheStore.Version(ctx, cache.AuthGlobalVersionKey)
	return fmt.Sprintf("auth:ctx:%d:%s", version, credentialKey)
}

func applyCachedAuth(c fiber.Ctx, cached cachedAuthContext) {
	c.Locals(userIDKey, cached.UserID)
	c.Locals(systemAdminKey, cached.SystemAdmin)
	c.Locals(mfaRequiredKey, cached.MFARequired)
	c.Locals(authResolvedKey, true)
}

func cachedAuthFrom(c fiber.Ctx, cacheStore *cache.Cache) (cachedAuthContext, bool) {
	credentialKey := credentialCacheKey(c)
	if cacheStore == nil || credentialKey == "" {
		return cachedAuthContext{}, false
	}
	var cached cachedAuthContext
	if !cacheStore.GetJSON(c.Context(), authContextCacheKey(c.Context(), cacheStore, credentialKey), &cached) || cached.UserID <= 0 {
		return cachedAuthContext{}, false
	}
	return cached, true
}

func IsShareLinkRequest(c fiber.Ctx) bool {
	if c.Method() != fiber.MethodGet && c.Method() != fiber.MethodHead {
		return false
	}
	path := strings.TrimSuffix(c.Path(), "/")
	return strings.HasPrefix(path, "/api/v1/share-links/")
}

func IsPublicRequest(c fiber.Ctx) bool {
	if c.Method() == fiber.MethodOptions {
		return true
	}
	if IsShareLinkRequest(c) {
		return true
	}
	if c.Method() != fiber.MethodGet && c.Method() != fiber.MethodHead {
		return false
	}
	path := strings.TrimSuffix(c.Path(), "/")
	if path == "/api/v1/instance" {
		return true
	}
	return strings.HasPrefix(path, "/api/v1/auth/invitations/")
}

func NewKratosClient(publicURL string) *ory.APIClient {
	cfg := ory.NewConfiguration()
	cfg.Servers = ory.ServerConfigurations{{URL: publicURL}} // e.g. http://kratos:4433
	return ory.NewAPIClient(cfg)
}

// RequireSession validates the Kratos session from either the session cookie
// (browser) or an "Authorization: Bearer <session token>" header (native/API clients).
func loadSession(k *ory.APIClient, c fiber.Ctx, ctx context.Context) (*ory.Session, bool) {
	req := k.FrontendAPI.ToSession(ctx)

	if token, ok := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer "); ok && token != "" {
		req = req.XSessionToken(token)
	} else if cookie := c.Get(fiber.HeaderCookie); cookie != "" {
		req = req.Cookie(cookie)
	} else {
		return nil, false
	}

	session, _, err := req.Execute()
	if err != nil || session == nil || session.Identity == nil ||
		session.Active == nil || !*session.Active {
		return nil, false
	}
	return session, true
}

func RequireSession(k *ory.APIClient, cacheStore *cache.Cache) fiber.Handler {
	return func(c fiber.Ctx) error {
		if IsShareLinkRequest(c) {
			if cached, ok := cachedAuthFrom(c, cacheStore); ok {
				applyCachedAuth(c, cached)
				return c.Next()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if session, ok := loadSession(k, c, ctx); ok {
				c.Locals(sessionKey, session)
			}
			cancel()
			return c.Next()
		}
		if IsPublicRequest(c) {
			return c.Next()
		}
		if cached, ok := cachedAuthFrom(c, cacheStore); ok {
			applyCachedAuth(c, cached)
			return c.Next()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		session, ok := loadSession(k, c, ctx)
		if !ok {
			return unauthorized(c)
		}
		c.Locals(sessionKey, session)
		return c.Next()
	}
}

// SessionFrom returns the Kratos session stored by RequireSession (nil if absent).
func SessionFrom(c fiber.Ctx) *ory.Session {
	return fiber.Locals[*ory.Session](c, sessionKey)
}

func unauthorized(c fiber.Ctx) error {
	return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
}

func mfaRequired(c fiber.Ctx) error {
	return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": "mfa_required"})
}
