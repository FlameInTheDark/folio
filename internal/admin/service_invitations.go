package admin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/url"
	"strings"
	"time"

	admindb "github.com/FlameInTheDark/folio/internal/database/admin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func HashInvitationToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func newInvitationToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func invitationStatus(now time.Time, acceptedAt, revokedAt pgtype.Timestamptz, expiresAt pgtype.Timestamptz) string {
	switch {
	case revokedAt.Valid:
		return "revoked"
	case acceptedAt.Valid:
		return "accepted"
	case !expiresAt.Valid || !expiresAt.Time.After(now):
		return "expired"
	default:
		return "pending"
	}
}

func invitationViewFromRow(row admindb.Invitation, creatorName string, now time.Time) InvitationView {
	return InvitationView{
		ID:          row.ID,
		Email:       row.Email,
		SystemAdmin: row.SystemAdmin,
		CreatedBy:   row.CreatedBy,
		CreatorName: creatorName,
		ExpiresAt:   row.ExpiresAt.Time,
		AcceptedAt:  timePtr(row.AcceptedAt),
		RevokedAt:   timePtr(row.RevokedAt),
		CreatedAt:   row.CreatedAt.Time,
		Status:      invitationStatus(now, row.AcceptedAt, row.RevokedAt, row.ExpiresAt),
	}
}

func (s *Service) ListInvitations(ctx context.Context, limit, offset int) ([]InvitationView, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.q.ListInvitationViews(ctx, admindb.ListInvitationViewsParams{
		PageSize:   int32(limit),
		PageOffset: int32(offset),
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	items := make([]InvitationView, 0, len(rows))
	for _, row := range rows {
		rowInv := admindb.Invitation{
			ID: row.ID, Email: row.Email, TokenHash: row.TokenHash, SystemAdmin: row.SystemAdmin,
			CreatedBy: row.CreatedBy, ExpiresAt: row.ExpiresAt, AcceptedAt: row.AcceptedAt,
			AcceptedBy: row.AcceptedBy, RevokedAt: row.RevokedAt, CreatedAt: row.CreatedAt,
		}
		items = append(items, invitationViewFromRow(rowInv, row.CreatorName, now))
	}
	return items, nil
}

func (s *Service) CreateInvitation(ctx context.Context, actorID int64, rawEmail string, systemAdmin bool, expiryDays int) (InvitationDelivery, error) {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	if _, err := mail.ParseAddress(email); err != nil || !strings.Contains(email, "@") {
		return InvitationDelivery{}, fmt.Errorf("%w: invalid email address", ErrInvalidInput)
	}
	if expiryDays <= 0 {
		expiryDays = 7
	}
	if expiryDays > 90 {
		return InvitationDelivery{}, fmt.Errorf("%w: invitation expiry must be between 1 and 90 days", ErrInvalidInput)
	}
	if _, err := s.q.GetUserByEmail(ctx, email); err == nil {
		return InvitationDelivery{}, ErrEmailExists
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return InvitationDelivery{}, err
	}
	token, err := newInvitationToken()
	if err != nil {
		return InvitationDelivery{}, err
	}
	tokenHash := HashInvitationToken(token)
	expiresAt := time.Now().Add(time.Duration(expiryDays) * 24 * time.Hour)
	settings, _ := s.GetSettings(ctx)
	var row admindb.Invitation
	var creatorName string
	var inviteID int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		if err := q.RevokePendingInvitationByEmail(ctx, email); err != nil {
			return err
		}
		inviteID = s.node.Generate().Int64()
		created, err := q.CreateInvitation(ctx, admindb.CreateInvitationParams{
			ID:          inviteID,
			Email:       email,
			TokenHash:   tokenHash,
			SystemAdmin: systemAdmin,
			CreatedBy:   actorID,
			ExpiresAt:   pgtype.Timestamptz{Time: expiresAt, Valid: true},
		})
		if err != nil {
			return err
		}
		row = created
		creator, _ := q.GetMember(ctx, actorID)
		creatorName = creator.Name
		return s.auditWith(ctx, q, actorID, "invitation.created", "invitation", fmt.Sprintf("%d", inviteID), map[string]any{
			"email": email, "system_admin": systemAdmin, "expires_at": expiresAt.UTC().Format(time.RFC3339),
		})
	})
	if err != nil {
		return InvitationDelivery{}, err
	}
	url := s.inviteURL(token)
	delivery := InvitationDelivery{
		InvitationView: invitationViewFromRow(row, creatorName, time.Now()),
		InviteURL:      url,
	}
	if s.mailer.Configured() {
		if err := s.mailer.SendInvitation(ctx, email, settings.Workspace.Name, url, expiresAt); err != nil {
			delivery.EmailError = err.Error()
			slog.Warn("unable to send invitation email", slog.String("email", email), slog.String("error", err.Error()))
		} else {
			delivery.EmailSent = true
		}
	}
	return delivery, nil
}

func (s *Service) ResendInvitation(ctx context.Context, actorID, id int64, expiryDays int) (InvitationDelivery, error) {
	if expiryDays <= 0 {
		expiryDays = 7
	}
	if expiryDays > 90 {
		return InvitationDelivery{}, fmt.Errorf("%w: invitation expiry must be between 1 and 90 days", ErrInvalidInput)
	}
	token, err := newInvitationToken()
	if err != nil {
		return InvitationDelivery{}, err
	}
	expiresAt := time.Now().Add(time.Duration(expiryDays) * 24 * time.Hour)
	settings, _ := s.GetSettings(ctx)
	var row admindb.Invitation
	var view InvitationView
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		updated, err := q.RotateInvitation(ctx, admindb.RotateInvitationParams{
			TokenHash: HashInvitationToken(token),
			ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
			ID:        id,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvitationGone
			}
			return err
		}
		row = updated
		iv, err := q.GetInvitationByID(ctx, id)
		if err != nil {
			return err
		}
		view = InvitationView{
			ID: updated.ID, Email: updated.Email, SystemAdmin: updated.SystemAdmin, CreatedBy: updated.CreatedBy,
			CreatorName: iv.CreatorName, ExpiresAt: updated.ExpiresAt.Time, CreatedAt: updated.CreatedAt.Time,
			Status: invitationStatus(time.Now(), updated.AcceptedAt, updated.RevokedAt, updated.ExpiresAt),
		}
		return s.auditWith(ctx, q, actorID, "invitation.resent", "invitation", fmt.Sprintf("%d", id), map[string]any{
			"email": updated.Email, "expires_at": expiresAt.UTC().Format(time.RFC3339),
		})
	})
	if err != nil {
		return InvitationDelivery{}, err
	}
	url := s.inviteURL(token)
	delivery := InvitationDelivery{InvitationView: view, InviteURL: url}
	if s.mailer.Configured() {
		if err := s.mailer.SendInvitation(ctx, row.Email, settings.Workspace.Name, url, expiresAt); err != nil {
			delivery.EmailError = err.Error()
			slog.Warn("unable to resend invitation email", slog.String("email", row.Email), slog.String("error", err.Error()))
		} else {
			delivery.EmailSent = true
		}
	}
	return delivery, nil
}

func (s *Service) RevokeInvitation(ctx context.Context, actorID, id int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := admindb.New(tx)
		row, err := q.GetInvitationByID(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		n, err := q.RevokeInvitation(ctx, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrInvitationGone
		}
		return s.auditWith(ctx, q, actorID, "invitation.revoked", "invitation", fmt.Sprintf("%d", id), map[string]any{
			"email": row.Email,
		})
	})
}

func (s *Service) inviteURL(token string) string {
	return fmt.Sprintf("%s/#/register?invite=%s", s.cfg.PublicURL, url.QueryEscape(token))
}

func (s *Service) ValidateInvitation(ctx context.Context, token string) InvitationValidation {
	token = strings.TrimSpace(token)
	if token == "" {
		return InvitationValidation{Valid: false, Reason: "invitation code is required"}
	}
	row, err := s.q.GetInvitationByTokenHash(ctx, HashInvitationToken(token))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return InvitationValidation{Valid: false, Reason: "invitation was not found"}
		}
		slog.Warn("unable to validate invitation", slog.String("error", err.Error()))
		return InvitationValidation{Valid: false, Reason: "unable to validate invitation"}
	}
	status := invitationStatus(time.Now(), row.AcceptedAt, row.RevokedAt, row.ExpiresAt)
	if status != "pending" {
		reason := "invitation is " + status
		return InvitationValidation{Valid: false, Reason: reason}
	}
	expires := row.ExpiresAt.Time
	return InvitationValidation{
		Valid:       true,
		Email:       row.Email,
		SystemAdmin: row.SystemAdmin,
		ExpiresAt:   &expires,
	}
}
