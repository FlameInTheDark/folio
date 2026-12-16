package auth

import (
	"context"
	"time"

	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

const userIDKey = "app.user_id"

// EnsureUser maps the Kratos identity to your snowflake user ID,
// creating the row on first sight. Run it after RequireSession.
func EnsureUser(db *pgxpool.Pool, node *snowflake.Node) fiber.Handler {
	return func(c fiber.Ctx) error {
		s := SessionFrom(c)
		if s == nil {
			return unauthorized(c)
		}

		email := ""
		if traits, ok := s.Identity.Traits.(map[string]interface{}); ok {
			email, _ = traits["email"].(string)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// On conflict, RETURNING gives back the existing snowflake ID;
		// the newly generated one is simply discarded.
		var userID int64
		err := db.QueryRow(ctx,
						   `INSERT INTO users (id, kratos_id, email)
						   VALUES ($1, $2, $3)
						   ON CONFLICT (kratos_id) DO UPDATE SET email = EXCLUDED.email
						   RETURNING id`,
						   node.Generate().Int64(), s.Identity.Id, email,
						  ).Scan(&userID)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "db error"})
		}

		c.Locals(userIDKey, userID)
		return c.Next()
	}
}

func UserIDFrom(c fiber.Ctx) int64 {
	return fiber.Locals[int64](c, userIDKey)
}
