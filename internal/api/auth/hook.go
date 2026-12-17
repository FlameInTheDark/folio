package auth

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"time"

	"github.com/FlameInTheDark/filo/internal/database/nodes"
	storageusage "github.com/FlameInTheDark/filo/internal/database/storageeusage"
	"github.com/FlameInTheDark/filo/internal/database/users"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pkg/errors"
)

type Kratos struct {
	Users        users.Querier
	Nodes        nodes.Querier
	StorageUsage storageusage.Querier
	Secret       string
	Node         *snowflake.Node
}

func NewKratosHook(users users.Querier, nodes nodes.Querier, storageUsage storageusage.Querier, node *snowflake.Node, secret string) *Kratos {
	return &Kratos{
		Users:        users,
		Nodes:        nodes,
		StorageUsage: storageUsage,
		Secret:       secret,
		Node:         node,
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

	uid, err := h.Users.EnsureUser(ctx, users.EnsureUserParams{
		ID:       h.Node.Generate().Int64(),
		KratosID: u,
		Email:    p.Traits.Email,
		Name:     p.Traits.Name,
	})
	if err != nil {
		slog.Error("unable to create new user", slog.String("error", err.Error()))
		return c.SendStatus(fiber.StatusInternalServerError)
	}

	_, err = h.Nodes.CreateRootNode(ctx, nodes.CreateRootNodeParams{
		ID:      h.Node.Generate().Int64(),
		OwnerID: uid,
		Name:    "root",
	})
	if err != nil {
		slog.Error("unable to create new user root node", slog.String("error", err.Error()))
		return c.SendStatus(fiber.StatusInternalServerError)
	}

	_, err = h.StorageUsage.CreateUserStorageUsage(ctx, uid)
	if err != nil {
		slog.Error("unable to create new user storage usage", slog.String("error", err.Error()))
		return c.SendStatus(fiber.StatusInternalServerError)
	}

	return c.SendStatus(fiber.StatusOK) // body is ignored with parse: false
}
