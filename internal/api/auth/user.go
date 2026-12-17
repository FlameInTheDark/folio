package auth

import (
	"context"
	"errors"
	"time"

	"github.com/FlameInTheDark/filo/internal/database/users"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const userIDKey = "app.user_id"

// ResolveUser looks up the local user created by the Kratos registration
// webhook and stores its snowflake ID in the request locals.
func ResolveUser(store users.Querier) fiber.Handler {
	return func(c fiber.Ctx) error {
		s := SessionFrom(c)
		if s == nil {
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

		c.Locals(userIDKey, user.ID)
		return c.Next()
	}
}

func UserIDFrom(c fiber.Ctx) int64 {
	return fiber.Locals[int64](c, userIDKey)
}
