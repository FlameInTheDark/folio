package auth

import (
	"context"
	"crypto/subtle"
	"time"

	"github.com/FlameInTheDark/filo/internal/database/users"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pkg/errors"
)

type Kratos struct {
	Users  users.Querier
	Secret string
	Node   *snowflake.Node
}

func NewKratosHook(users users.Querier, node *snowflake.Node, secret string) *Kratos {
	return &Kratos{
		Users: users,
		Secret: secret,
		Node: node,
	}
}

type registrationPayload struct {
	IdentityID string `json:"identity_id"`
	Traits     struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	} `json:"traits"`
}

func (h *Kratos) AfterRegistration(c fiber.Ctx) error {
	if subtle.ConstantTimeCompare([]byte(c.Get("X-Webhook-Secret")), []byte(h.Secret)) != 1 {
		return c.SendStatus(fiber.StatusUnauthorized)
	}

	var p registrationPayload
	if err := c.Bind().JSON(&p); err != nil || p.IdentityID == "" || p.Traits.Email == "" {
		return c.SendStatus(fiber.StatusBadRequest)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var u pgtype.UUID
	err := u.Scan(p.IdentityID)
	if err != nil {
		return errors.Wrap(err, "unable to scan UUID from kratos")
	}

	if _, err := h.Users.EnsureUser(ctx, users.EnsureUserParams{
		ID:       h.Node.Generate().Int64(),
		KratosID: u,
		Email:    p.Traits.Email,
		Name:     p.Traits.Name,
	}); err != nil {
		return c.SendStatus(fiber.StatusInternalServerError)
	}
	return c.SendStatus(fiber.StatusOK) // body is ignored with parse: false
}
