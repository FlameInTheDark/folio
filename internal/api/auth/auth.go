package auth

import (
	"context"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	ory "github.com/ory/client-go"
)

const sessionKey = "kratos.session"

func NewKratosClient(publicURL string) *ory.APIClient {
	cfg := ory.NewConfiguration()
	cfg.Servers = ory.ServerConfigurations{{URL: publicURL}} // e.g. http://kratos:4433
	return ory.NewAPIClient(cfg)
}

// RequireSession validates the Kratos session from either the session cookie
// (browser) or an "Authorization: Bearer <session token>" header (native/API clients).
func RequireSession(k *ory.APIClient) fiber.Handler {
	return func(c fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		req := k.FrontendAPI.ToSession(ctx)

		if token, ok := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer "); ok && token != "" {
			req = req.XSessionToken(token)
		} else if cookie := c.Get(fiber.HeaderCookie); cookie != "" {
			req = req.Cookie(cookie)
		} else {
			return unauthorized(c)
		}

		session, _, err := req.Execute()
		if err != nil || session == nil || session.Identity == nil ||
			session.Active == nil || !*session.Active {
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
