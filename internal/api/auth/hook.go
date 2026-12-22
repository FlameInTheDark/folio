package auth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/FlameInTheDark/folio/internal/admin"
	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/FlameInTheDark/folio/internal/database/files"
	"github.com/FlameInTheDark/folio/internal/database/nodes"
	storageusage "github.com/FlameInTheDark/folio/internal/database/storageeusage"
	"github.com/FlameInTheDark/folio/internal/database/users"
	"github.com/bwmarrin/snowflake"
	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	pkgerrors "github.com/pkg/errors"
)

var (
	errInvitationRequired = errors.New("an invitation is required to register")
	errInvitationInvalid  = errors.New("invitation is invalid, expired, or was already used")
)

type Kratos struct {
	pool         *pgxpool.Pool
	Users        *users.Queries
	Nodes        *nodes.Queries
	Files        *files.Queries
	StorageUsage *storageusage.Queries
	Admin        *admin.Service
	KratosAdmin  *KratosAdmin
	Secret       string
	Node         *snowflake.Node
}

func NewKratosHook(pool *pgxpool.Pool, node *snowflake.Node, secret string, adminService *admin.Service, kratosAdmin *KratosAdmin) *Kratos {
	return &Kratos{
		pool:         pool,
		Users:        users.New(pool),
		Nodes:        nodes.New(pool),
		Files:        files.New(pool),
		StorageUsage: storageusage.New(pool),
		Admin:        adminService,
		KratosAdmin:  kratosAdmin,
		Secret:       secret,
		Node:         node,
	}
}

type registrationPayload struct {
	IdentityID string `json:"identity_id"`
	Traits     struct {
		Email      string `json:"email"`
		Name       string `json:"name"`
		InviteCode string `json:"invite_code"`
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

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var identityUUID pgtype.UUID
	if err := identityUUID.Scan(p.IdentityID); err != nil {
		return pkgerrors.Wrap(err, "unable to scan UUID from kratos")
	}

	settings := admin.DefaultSettings(admin.Defaults{})
	if h.Admin != nil {
		if loaded, err := h.Admin.GetSettings(ctx); err == nil {
			settings = loaded
		} else {
			slog.Warn("unable to load instance settings during registration", slog.String("error", err.Error()))
			return c.SendStatus(fiber.StatusInternalServerError)
		}
	}

	email := strings.ToLower(strings.TrimSpace(p.Traits.Email))
	name := strings.TrimSpace(p.Traits.Name)
	inviteToken := strings.TrimSpace(p.Traits.InviteCode)
	if name == "" {
		if index := strings.IndexByte(email, '@'); index > 0 {
			name = email[:index]
		} else {
			name = email
		}
	}

	cleanupIdentity := func() {
		if h.KratosAdmin == nil {
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if err := h.KratosAdmin.DeleteIdentity(cleanupCtx, p.IdentityID); err != nil {
			slog.Warn("unable to clean up rejected kratos identity",
				slog.String("identity_id", p.IdentityID), slog.String("error", err.Error()))
		}
	}

	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		udb := h.Users.WithTx(tx)
		ndb := h.Nodes.WithTx(tx)
		fdb := h.Files.WithTx(tx)
		sdb := h.StorageUsage.WithTx(tx)
		adb := admindb.New(tx)

		if err := udb.LockUserRegistration(ctx); err != nil {
			return err
		}
		userCount, err := udb.CountUsers(ctx)
		if err != nil {
			return err
		}

		var invite *admindb.Invitation
		if inviteToken != "" {
			row, err := adb.GetInvitationByTokenHash(ctx, admin.HashInvitationToken(inviteToken))
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return errInvitationInvalid
				}
				return err
			}
			if row.AcceptedAt.Valid || row.RevokedAt.Valid || !row.ExpiresAt.Valid || !row.ExpiresAt.Time.After(time.Now()) {
				return errInvitationInvalid
			}
			if !strings.EqualFold(strings.TrimSpace(row.Email), email) {
				return errInvitationInvalid
			}
			invite = &row
		} else if settings.Registration.InviteOnly {
			return errInvitationRequired
		}

		uid, err := udb.EnsureUser(ctx, users.EnsureUserParams{
			ID:          h.Node.Generate().Int64(),
			KratosID:    identityUUID,
			Email:       email,
			Name:        name,
			SystemAdmin: userCount == 0 || (invite != nil && invite.SystemAdmin),
		})
		if err != nil {
			return err
		}

		rootNode, err := ndb.CreateRootNode(ctx, nodes.CreateRootNodeParams{
			ID:      h.Node.Generate().Int64(),
			OwnerID: uid,
			Name:    "root",
		})
		if err != nil {
			return err
		}

		profileConfig, err := json.Marshal(settings.AI.Ingest)
		if err != nil {
			return err
		}
		profile, err := fdb.EnsureDefaultIngestProfile(ctx, files.EnsureDefaultIngestProfileParams{
			OwnerID: uid,
			Config:  profileConfig,
		})
		if err != nil {
			return err
		}
		if err := fdb.EnsureRootIngestPolicy(ctx, files.EnsureRootIngestPolicyParams{
			NodeID:    rootNode.ID,
			ProfileID: profile.ID,
		}); err != nil {
			return err
		}

		if _, err := sdb.CreateUserStorageUsage(ctx, uid); err != nil {
			return err
		}
		quota := settings.Storage.DefaultQuotaBytes
		if quota > 0 {
			if _, err := sdb.SetUserQuota(ctx, storageusage.SetUserQuotaParams{
				OwnerID:    uid,
				QuotaBytes: &quota,
			}); err != nil {
				return err
			}
		}

		if invite != nil {
			consumed, err := adb.ConsumeInvitation(ctx, admindb.ConsumeInvitationParams{
				ID:         invite.ID,
				AcceptedBy: uid,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return errInvitationInvalid
				}
				return err
			}
			meta, _ := json.Marshal(map[string]any{"email": email})
			if err := adb.InsertAuditLog(ctx, admindb.InsertAuditLogParams{
				ID:         h.Node.Generate().Int64(),
				ActorID:    uid,
				Action:     "invitation.accepted",
				TargetType: "invitation",
				TargetID:   strconv.FormatInt(consumed.ID, 10),
				Metadata:   meta,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errInvitationRequired) || errors.Is(err, errInvitationInvalid) {
			slog.Warn("registration rejected by invitation policy",
				slog.String("identity_id", p.IdentityID), slog.String("email", email), slog.String("error", err.Error()))
			cleanupIdentity()
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": err.Error()})
		}
		slog.Error("unable to commit user create transaction", slog.String("error", err.Error()))
		cleanupIdentity()
		return c.SendStatus(fiber.StatusInternalServerError)
	}

	if inviteToken != "" && h.KratosAdmin != nil {
		traitCtx, traitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer traitCancel()
		if err := h.KratosAdmin.RemoveTrait(traitCtx, p.IdentityID, "invite_code"); err != nil {
			slog.Warn("unable to remove invite_code trait after registration",
				slog.String("identity_id", p.IdentityID), slog.String("error", err.Error()))
		}
	}
	return c.SendStatus(fiber.StatusOK)
}
